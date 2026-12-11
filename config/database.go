package config

import (
	"log"
	"os"

	"be_silapor/model"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// DB adalah variabel global yang menyimpan koneksi database
// Bisa diakses dari package lain dengan config.DB
var DB *gorm.DB

// ConnectDatabase membuka koneksi ke database Supabase PostgreSQL
// Dipanggil sekali saat aplikasi pertama kali dijalankan di main.go
func ConnectDatabase() {
	// Membaca connection string dari variabel SUPABASE_DSN di file .env
	// Format DSN: postgresql://user:password@host:port/dbname
	dsn := os.Getenv("SUPABASE_DSN")

	var err error
	// Membuka koneksi menggunakan GORM dengan driver PostgreSQL
	// PreferSimpleProtocol: true → wajib untuk Supabase pooler di port 6543
	// Tanpa ini, koneksi ke Supabase bisa gagal karena protokol yang tidak kompatibel
	DB, err = gorm.Open(postgres.New(postgres.Config{
		DSN:                  dsn,
		PreferSimpleProtocol: true,
	}), &gorm.Config{
		// LogMode Info: menampilkan query SQL di terminal untuk keperluan debugging
		Logger: logger.Default.LogMode(logger.Info),
	})
	if err != nil {
		// Jika koneksi gagal, aplikasi langsung berhenti (Fatal)
		// Karena tanpa database, aplikasi tidak bisa berjalan sama sekali
		log.Fatal("Gagal koneksi ke database: ", err)
	}

	log.Println("Berhasil terhubung ke database Supabase")

	// Tambahkan kolom bukti_selesai secara manual jika belum ada,
	// agar tidak memicu error AutoMigrate pada relasi tabel users.
	if !DB.Migrator().HasColumn(&model.Laporan{}, "BuktiSelesai") {
		err = DB.Migrator().AddColumn(&model.Laporan{}, "BuktiSelesai")
		if err != nil {
			log.Println("Peringatan: Gagal menambahkan kolom bukti_selesai:", err)
		} else {
			log.Println("Berhasil menambahkan kolom bukti_selesai ke tabel laporan.")
		}
	} else {
		log.Println("Kolom bukti_selesai sudah ada di tabel laporan.")
	}

	// Migrasi manual untuk kolom PetugasID, TenggatWaktu, Rating, Feedback, AlasanPenolakan, BuktiPenolakan
	columnsToAdd := []string{"PetugasID", "TenggatWaktu", "Rating", "Feedback", "AlasanPenolakan", "BuktiPenolakan", "EskalasiOtomatis"}
	for _, col := range columnsToAdd {
		if !DB.Migrator().HasColumn(&model.Laporan{}, col) {
			err = DB.Migrator().AddColumn(&model.Laporan{}, col)
			if err != nil {
				log.Println("Peringatan: Gagal menambahkan kolom", col, ":", err)
			} else {
				log.Println("Berhasil menambahkan kolom", col, "ke tabel laporan.")
			}
		}
	}

	// Update constraint status & role
	DB.Exec(`
		ALTER TABLE laporan DROP CONSTRAINT IF EXISTS laporan_status_check;
		ALTER TABLE laporan ADD CONSTRAINT laporan_status_check 
		CHECK (status IN ('ditinjau', 'diterima', 'diproses', 'selesai', 'ditolak', 'dilaporkan', 'ditugaskan', 'dikerjakan'));

		ALTER TABLE users DROP CONSTRAINT IF EXISTS users_role_check;
		ALTER TABLE users ADD CONSTRAINT users_role_check 
		CHECK (role IN ('admin', 'petugas', 'mahasiswa', 'dosen', 'staff'));

		ALTER TABLE users ADD COLUMN IF NOT EXISTS email VARCHAR(255);
		ALTER TABLE users ADD COLUMN IF NOT EXISTS has_password BOOLEAN NOT NULL DEFAULT TRUE;
	`)

	// Migrasi untuk tabel baru Notifikasi secara manual karena AutoMigrate GORM bentrok dengan relasi users
	err = DB.Exec(`
		CREATE TABLE IF NOT EXISTS notifikasi (
			id SERIAL PRIMARY KEY,
			user_id BIGINT NOT NULL,
			laporan_id BIGINT,
			pesan TEXT NOT NULL,
			is_read BOOLEAN DEFAULT FALSE,
			created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
		);

		CREATE TABLE IF NOT EXISTS password_reset_tokens (
			id SERIAL PRIMARY KEY,
			user_id BIGINT NOT NULL,
			token_hash VARCHAR(255) NOT NULL,
			expires_at TIMESTAMP WITH TIME ZONE NOT NULL,
			used BOOLEAN DEFAULT FALSE,
			created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
		);
	`).Error

	if err != nil {
		log.Println("Peringatan: Gagal membuat tabel notifikasi / password_reset_tokens:", err)
	}

	// Kolom verifikasi email & batas percobaan OTP (dipisah agar kegagalan blok lain tidak membatalkannya)
	if err := DB.Exec(`
		ALTER TABLE users ADD COLUMN IF NOT EXISTS email_verified BOOLEAN DEFAULT FALSE;
		ALTER TABLE password_reset_tokens ADD COLUMN IF NOT EXISTS attempts INT DEFAULT 0;
		ALTER TABLE password_reset_tokens ADD COLUMN IF NOT EXISTS purpose VARCHAR(20) DEFAULT 'reset_password';
		ALTER TABLE password_reset_tokens ADD COLUMN IF NOT EXISTS email VARCHAR(255);
	`).Error; err != nil {
		log.Println("Peringatan: Gagal menambahkan kolom verifikasi email / OTP:", err)
	}

	log.Println("Koneksi database berhasil.")
}
