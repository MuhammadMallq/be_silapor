package email

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"log"
	"net/http"
	"net/mail"
	"os"
	"strconv"
	"time"

	"gopkg.in/gomail.v2"
)

// SendOTP mengirimkan email berisikan kode OTP untuk pemulihan password
func SendOTP(toEmail, toName, otp string) error {
	return sendOTPMail(toEmail, toName, otp,
		"Kode OTP Reset Password SiLapor",
		"Reset Password Akun",
		"Kami menerima permintaan untuk mereset kata sandi akun SiLapor Anda. Gunakan kode OTP berikut untuk melanjutkan:")
}

// SendEmailVerificationOTP mengirimkan kode OTP untuk membuktikan kepemilikan email pemulihan
func SendEmailVerificationOTP(toEmail, toName, otp string) error {
	return sendOTPMail(toEmail, toName, otp,
		"Kode Verifikasi Email SiLapor",
		"Verifikasi Email Pemulihan",
		"Email ini didaftarkan sebagai email pemulihan akun SiLapor Anda. Masukkan kode berikut di halaman Profil untuk memverifikasinya:")
}

func sendOTPMail(toEmail, toName, otp, subject, heading, intro string) error {
	smtpHost := os.Getenv("SMTP_HOST")
	smtpPortStr := os.Getenv("SMTP_PORT")
	smtpUser := os.Getenv("SMTP_USER")
	smtpPass := os.Getenv("SMTP_PASS")
	smtpFrom := os.Getenv("SMTP_FROM")
	brevoKey := os.Getenv("BREVO_API_KEY")

	if smtpFrom == "" {
		smtpFrom = "SiLapor Kampus <no-reply@silapor.ac.id>"
	}

	// Mode pengembangan: tanpa Brevo maupun SMTP, OTP hanya dicatat ke log server
	if brevoKey == "" && (smtpHost == "" || smtpUser == "" || smtpPass == "") {
		log.Printf("[DEV EMAIL SIMULATOR] %s ke %s (%s). KODE OTP: %s\n", subject, toEmail, toName, otp)
		return nil
	}

	htmlBody := fmt.Sprintf(`
	<!DOCTYPE html>
	<html>
	<head>
		<meta charset="utf-8">
		<style>
			body { font-family: 'Helvetica Neue', Helvetica, Arial, sans-serif; background-color: #f8fafc; padding: 20px; color: #1e293b; }
			.container { max-width: 520px; margin: 0 auto; background: #ffffff; border-radius: 16px; padding: 32px; border: 1px solid #e2e8f0; }
			.logo { font-size: 24px; font-weight: bold; margin-bottom: 20px; }
			.logo span.si { color: #f97316; }
			.logo span.lapor { color: #4f46e5; }
			.otp-box { background: #f1f5f9; border-radius: 12px; padding: 16px; text-align: center; margin: 24px 0; font-size: 32px; font-weight: 800; letter-spacing: 8px; color: #4f46e5; border: 1px dashed #cbd5e1; }
			.footer { margin-top: 32px; font-size: 12px; color: #64748b; line-height: 1.5; border-top: 1px solid #f1f5f9; padding-top: 16px; }
		</style>
	</head>
	<body>
		<div class="container">
			<div class="logo"><span class="si">Si</span><span class="lapor">Lapor</span></div>
			<h2>%s</h2>
			<p>Halo <strong>%s</strong>,</p>
			<p>%s</p>
			<div class="otp-box">%s</div>
			<p>Kode ini berlaku selama <strong>15 menit</strong>. Jangan bagikan kode ini kepada siapapun termasuk petugas kampus.</p>
			<div class="footer">
				<p>Jika Anda tidak merasa melakukan permintaan ini, silakan abaikan email ini. Akun Anda tetap aman.</p>
			</div>
		</div>
	</body>
	</html>
	`, heading, html.EscapeString(toName), intro, otp)

	var err error
	if brevoKey != "" {
		// Brevo lewat HTTPS (port 443): dipakai di Railway karena port SMTP keluar diblokir
		err = sendViaBrevo(brevoKey, smtpFrom, toEmail, toName, subject, htmlBody)
	} else {
		port := 587
		if p, perr := strconv.Atoi(smtpPortStr); perr == nil && p > 0 {
			port = p
		}
		m := gomail.NewMessage()
		m.SetHeader("From", smtpFrom)
		m.SetHeader("To", toEmail)
		m.SetHeader("Subject", subject)
		m.SetBody("text/html", htmlBody)
		err = gomail.NewDialer(smtpHost, port, smtpUser, smtpPass).DialAndSend(m)
	}

	if err != nil {
		// Kode OTP sengaja tidak ikut dicatat agar tidak bocor lewat log server
		log.Printf("Peringatan: Gagal mengirim email %q ke %s: %v\n", subject, toEmail, err)
		return err
	}
	return nil
}

// brevoURL dapat diganti saat pengujian
var brevoURL = "https://api.brevo.com/v3/smtp/email"

type brevoContact struct {
	Name  string `json:"name,omitempty"`
	Email string `json:"email"`
}

// sendViaBrevo mengirim email transaksional lewat API HTTP Brevo
func sendViaBrevo(apiKey, from, toEmail, toName, subject, htmlBody string) error {
	sender := brevoContact{Name: "SiLapor", Email: from}
	if addr, err := mail.ParseAddress(from); err == nil {
		sender.Email = addr.Address
		if addr.Name != "" {
			sender.Name = addr.Name
		}
	}

	payload, err := json.Marshal(map[string]any{
		"sender":      sender,
		"to":          []brevoContact{{Name: toName, Email: toEmail}},
		"subject":     subject,
		"htmlContent": htmlBody,
	})
	if err != nil {
		return err
	}

	req, err := http.NewRequest(http.MethodPost, brevoURL, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("api-key", apiKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("brevo menolak permintaan (HTTP %d): %s", resp.StatusCode, bytes.TrimSpace(detail))
	}
	return nil
}
