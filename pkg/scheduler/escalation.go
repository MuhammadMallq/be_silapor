package scheduler

import (
	"log"
	"strconv"
	"time"

	"be_silapor/model"
	"be_silapor/repository"
)

const escalationInterval = 5 * time.Minute

// StartEscalationScheduler menjalankan eskalasi SLA sekali saat server start, lalu setiap 5 menit.
func StartEscalationScheduler() {
	go func() {
		ticker := time.NewTicker(escalationInterval)
		defer ticker.Stop()
		for {
			processEscalations()
			<-ticker.C
		}
	}()
}

func processEscalations() {
	laporans, err := repository.EscalateOverdueLaporan()
	if err != nil {
		log.Println("Peringatan: gagal menjalankan eskalasi SLA:", err)
		return
	}
	if len(laporans) == 0 {
		return
	}

	admins, _ := repository.FindAllAdmin()
	for _, lap := range laporans {
		id := lap.ID
		repository.CreateRiwayat(&model.RiwayatStatus{
			LaporanID:  id,
			Status:     lap.Status,
			Keterangan: "Sistem: Prioritas dinaikkan otomatis menjadi tinggi karena melewati tenggat SLA",
		})

		pesan := "⚠️ Laporan #" + strconv.Itoa(int(id)) + " melewati tenggat SLA, prioritas dinaikkan otomatis menjadi tinggi: " +
			lap.Deskripsi + " (" + lap.Lokasi + ")"
		for _, uid := range penerimaEskalasi(lap.PetugasID, admins) {
			repository.CreateNotifikasi(&model.Notifikasi{UserID: uid, LaporanID: &id, Pesan: pesan})
		}
	}
	log.Printf("Eskalasi SLA: %d laporan dinaikkan ke prioritas tinggi\n", len(laporans))
}

// penerimaEskalasi: petugas yang ditugaskan (jika ada) dan semua admin, tanpa duplikat.
func penerimaEskalasi(petugasID *uint, admins []model.User) []uint {
	seen := map[uint]bool{}
	var ids []uint
	add := func(id uint) {
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if petugasID != nil {
		add(*petugasID)
	}
	for _, a := range admins {
		add(a.ID)
	}
	return ids
}
