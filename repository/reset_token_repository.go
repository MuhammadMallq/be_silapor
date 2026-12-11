package repository

import (
	"be_silapor/config"
	"be_silapor/model"
	"time"

	"gorm.io/gorm"
)

// CreateResetToken membuat token OTP baru
func CreateResetToken(token *model.PasswordResetToken) error {
	return config.DB.Create(token).Error
}

// FindActiveToken mengambil OTP aktif terbaru milik pengguna untuk tujuan tertentu
func FindActiveToken(userID uint, purpose string) (*model.PasswordResetToken, error) {
	var token model.PasswordResetToken
	err := config.DB.
		Where("user_id = ? AND purpose = ? AND used = ? AND expires_at > ?", userID, purpose, false, time.Now()).
		Order("id DESC").
		First(&token).Error
	if err != nil {
		return nil, err
	}
	return &token, nil
}

// ReserveTokenAttempt menambah hitungan percobaan secara atomik.
// Mengembalikan false jika batas percobaan sudah tercapai atau token tidak aktif lagi.
func ReserveTokenAttempt(id uint, maxAttempts int) (bool, error) {
	res := config.DB.Model(&model.PasswordResetToken{}).
		Where("id = ? AND used = ? AND attempts < ? AND expires_at > ?", id, false, maxAttempts, time.Now()).
		UpdateColumn("attempts", gorm.Expr("attempts + 1"))
	return res.RowsAffected == 1, res.Error
}

// ClaimToken menandai token terpakai; false jika token sudah dipakai permintaan lain
func ClaimToken(id uint) (bool, error) {
	res := config.DB.Model(&model.PasswordResetToken{}).
		Where("id = ? AND used = ?", id, false).
		Update("used", true)
	return res.RowsAffected == 1, res.Error
}

// FindTokenTimesSince mengambil waktu pembuatan OTP pengguna sejak waktu tertentu (untuk jeda & batas per jam)
func FindTokenTimesSince(userID uint, purpose string, since time.Time) ([]time.Time, error) {
	var times []time.Time
	err := config.DB.Model(&model.PasswordResetToken{}).
		Where("user_id = ? AND purpose = ? AND created_at > ?", userID, purpose, since).
		Pluck("created_at", &times).Error
	return times, err
}

// InvalidateOldTokensForUser membatalkan OTP lama milik pengguna untuk tujuan tertentu saat meminta OTP baru
func InvalidateOldTokensForUser(userID uint, purpose string) error {
	return config.DB.Model(&model.PasswordResetToken{}).
		Where("user_id = ? AND purpose = ? AND used = ?", userID, purpose, false).
		Update("used", true).Error
}
