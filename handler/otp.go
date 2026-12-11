package handler

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"math/big"
	"sort"
	"time"

	"be_silapor/model"
	"be_silapor/repository"

	"github.com/gofiber/fiber/v2"
)

const (
	otpPurposeResetPassword = "reset_password"
	otpPurposeVerifyEmail   = "verify_email"

	otpTTL         = 15 * time.Minute
	otpMaxAttempts = 5                // salah lebih dari ini -> harus minta OTP baru
	otpCooldown    = 60 * time.Second // jeda minimal antar permintaan OTP
	otpMaxPerHour  = 5                // maksimal OTP yang diminta per jam per pengguna
)

// hashOTP menghitung hash OTP yang disimpan di database (OTP mentah tidak pernah disimpan)
func hashOTP(username, otp string) string {
	h := sha256.Sum256([]byte(fmt.Sprintf("%s:%s", username, otp)))
	return hex.EncodeToString(h[:])
}

// otpMatches membandingkan OTP dengan hash tersimpan dalam waktu konstan
func otpMatches(storedHash, username, otp string) bool {
	return subtle.ConstantTimeCompare([]byte(storedHash), []byte(hashOTP(username, otp))) == 1
}

// otpRequestWait menghitung berapa lama pengguna harus menunggu sebelum boleh meminta OTP baru.
// recent berisi waktu pembuatan OTP dalam 1 jam terakhir. Nilai 0 berarti boleh langsung.
func otpRequestWait(recent []time.Time, now time.Time) time.Duration {
	if len(recent) == 0 {
		return 0
	}
	ts := append([]time.Time(nil), recent...)
	sort.Slice(ts, func(i, j int) bool { return ts[i].Before(ts[j]) })

	wait := ts[len(ts)-1].Add(otpCooldown).Sub(now)
	if len(ts) >= otpMaxPerHour {
		// tunggu sampai jumlah OTP dalam 1 jam terakhir turun di bawah batas
		if w := ts[len(ts)-otpMaxPerHour].Add(time.Hour).Sub(now); w > wait {
			wait = w
		}
	}
	if wait < 0 {
		return 0
	}
	return wait
}

// waitMessage memformat sisa waktu tunggu untuk ditampilkan ke pengguna
func waitMessage(wait time.Duration) string {
	if wait >= time.Minute {
		return fmt.Sprintf("Terlalu banyak permintaan kode OTP. Coba lagi dalam %d menit.", int(wait.Round(time.Minute).Minutes()))
	}
	return fmt.Sprintf("Tunggu %d detik sebelum meminta kode OTP baru.", int(wait.Round(time.Second).Seconds()))
}

// issueOTP membuat OTP baru untuk pengguna setelah memeriksa jeda & batas per jam.
// Jika wait > 0, OTP tidak dibuat dan pengguna harus menunggu selama wait.
func issueOTP(user *model.User, purpose, targetEmail string) (otp string, wait time.Duration, err error) {
	now := time.Now()
	recent, err := repository.FindTokenTimesSince(user.ID, purpose, now.Add(-time.Hour))
	if err != nil {
		return "", 0, err
	}
	if wait = otpRequestWait(recent, now); wait > 0 {
		return "", wait, nil
	}

	n, err := rand.Int(rand.Reader, big.NewInt(900000))
	if err != nil {
		return "", 0, err
	}
	otp = fmt.Sprintf("%06d", n.Int64()+100000)

	_ = repository.InvalidateOldTokensForUser(user.ID, purpose)
	err = repository.CreateResetToken(&model.PasswordResetToken{
		UserID:    user.ID,
		TokenHash: hashOTP(user.Username, otp),
		ExpiresAt: now.Add(otpTTL),
		Purpose:   purpose,
		Email:     targetEmail,
	})
	return otp, 0, err
}

// checkOTP memeriksa OTP terhadap token aktif milik pengguna.
// Mengembalikan token jika benar; jika salah, status HTTP dan pesan untuk pengguna.
func checkOTP(user *model.User, purpose, otp string) (*model.PasswordResetToken, int, string) {
	const tooMany = "Kode OTP sudah 5 kali salah. Silakan minta kode OTP baru."

	tok, err := repository.FindActiveToken(user.ID, purpose)
	if err != nil || tok == nil {
		return nil, fiber.StatusBadRequest, "kode OTP salah atau sudah kedaluwarsa"
	}
	ok, err := repository.ReserveTokenAttempt(tok.ID, otpMaxAttempts)
	if err != nil {
		return nil, fiber.StatusInternalServerError, "gagal memverifikasi kode OTP"
	}
	if !ok {
		return nil, fiber.StatusTooManyRequests, tooMany
	}
	if !otpMatches(tok.TokenHash, user.Username, otp) {
		left := otpMaxAttempts - (tok.Attempts + 1)
		if left <= 0 {
			return nil, fiber.StatusTooManyRequests, tooMany
		}
		return nil, fiber.StatusBadRequest, fmt.Sprintf("Kode OTP salah. Sisa percobaan: %d.", left)
	}
	claimed, err := repository.ClaimToken(tok.ID)
	if err != nil || !claimed {
		return nil, fiber.StatusBadRequest, "kode OTP salah atau sudah kedaluwarsa"
	}
	return tok, fiber.StatusOK, ""
}
