package handler

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"be_silapor/model"
	"be_silapor/pkg/email"
	"be_silapor/repository"

	"github.com/gofiber/fiber/v2"
	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

// ValidatePasswordComplexity memastikan password memenuhi kriteria kuat:
// minimal 8 karakter, huruf besar, huruf kecil, angka, dan karakter khusus
func ValidatePasswordComplexity(password string) error {
	if len(password) < 8 {
		return errors.New("password minimal 8 karakter")
	}
	if !regexp.MustCompile(`[A-Z]`).MatchString(password) {
		return errors.New("password harus mengandung minimal 1 huruf besar (A-Z)")
	}
	if !regexp.MustCompile(`[a-z]`).MatchString(password) {
		return errors.New("password harus mengandung minimal 1 huruf kecil (a-z)")
	}
	if !regexp.MustCompile(`[0-9]`).MatchString(password) {
		return errors.New("password harus mengandung minimal 1 angka (0-9)")
	}
	if !regexp.MustCompile(`[!@#$%^&*()_+\-=\[\]{};':"\\|,.<>\/?~]`).MatchString(password) {
		return errors.New("password harus mengandung minimal 1 karakter khusus / simbol")
	}
	return nil
}

// maskEmail menyamarkan email untuk privasi (contoh: r***i@gmail.com)
func maskEmail(em string) string {
	parts := strings.Split(em, "@")
	if len(parts) != 2 {
		return em
	}
	name := parts[0]
	domain := parts[1]
	if len(name) <= 2 {
		return name[:1] + "***@" + domain
	}
	return name[:1] + "***" + name[len(name)-1:] + "@" + domain
}

// Register godoc
// @Summary Register user baru
// @Description Mendaftarkan akun pelapor baru (role selalu mahasiswa)
// @Tags Auth
// @Accept json
// @Produce json
// @Param body body model.RegisterRequest true "Request body"
// @Success 201 {object} model.Response
// @Failure 400 {object} model.Response
// @Failure 409 {object} model.Response
// @Router /api/register [post]
func Register(c *fiber.Ctx) error {
	var req model.RegisterRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(model.Response{
			Message: "payload tidak valid",
			Error:   err.Error(),
		})
	}

	// Validate required fields
	if strings.TrimSpace(req.Nama) == "" || strings.TrimSpace(req.Username) == "" || req.Password == "" {
		return c.Status(fiber.StatusBadRequest).JSON(model.Response{
			Message: "Nama, username, dan password wajib diisi",
		})
	}

	// Validasi password kuat
	if err := ValidatePasswordComplexity(req.Password); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(model.Response{
			Message: err.Error(),
		})
	}

	// Check if username already exists
	existingUser, _ := repository.FindUserByUsername(req.Username)
	if existingUser != nil {
		return c.Status(fiber.StatusConflict).JSON(model.Response{
			Message: "username sudah digunakan",
		})
	}

	// Check email jika diisi
	req.Email = strings.TrimSpace(req.Email)
	if req.Email != "" {
		existingEmailUser, _ := repository.FindUserByIdentifier(req.Email)
		if existingEmailUser != nil {
			return c.Status(fiber.StatusConflict).JSON(model.Response{
				Message: "email sudah digunakan oleh akun lain",
			})
		}
	}

	// Hash password
	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(model.Response{
			Message: "gagal membuat hash password",
			Error:   err.Error(),
		})
	}

	// Set default role
	role := "mahasiswa"

	user := model.User{
		Nama:        req.Nama,
		Username:    req.Username,
		Email:       req.Email,
		Password:    string(hashedPassword),
		HasPassword: true,
		Role:        role,
	}

	if err := repository.CreateUser(&user); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(model.Response{
			Message: "gagal mendaftarkan user",
			Error:   err.Error(),
		})
	}

	return c.Status(fiber.StatusCreated).JSON(model.Response{
		Message: "register berhasil",
		Data:    user,
	})
}

// Login godoc
// @Summary Login user
// @Description Login dengan username/email dan password, mengembalikan JWT token
// @Tags Auth
// @Accept json
// @Produce json
// @Param body body model.LoginRequest true "Request body"
// @Success 200 {object} model.Response
// @Failure 400 {object} model.Response
// @Failure 401 {object} model.Response
// @Router /api/login [post]
func Login(c *fiber.Ctx) error {
	var req model.LoginRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(model.Response{
			Message: "payload tidak valid",
			Error:   err.Error(),
		})
	}

	if req.Username == "" || req.Password == "" {
		return c.Status(fiber.StatusBadRequest).JSON(model.Response{
			Message: "username dan password wajib diisi",
		})
	}

	// Find user by username or email (case-insensitive)
	user, err := repository.FindUserByIdentifier(strings.TrimSpace(req.Username))
	if err != nil {
		return c.Status(fiber.StatusUnauthorized).JSON(model.Response{
			Message: "username atau password salah",
		})
	}

	// Verify password
	if err := bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(req.Password)); err != nil {
		return c.Status(fiber.StatusUnauthorized).JSON(model.Response{
			Message: "username atau password salah",
		})
	}

	// Generate JWT
	claims := jwt.MapClaims{
		"user_id":  user.ID,
		"username": user.Username,
		"role":     user.Role,
		"exp":      time.Now().Add(24 * time.Hour).Unix(),
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	secret := os.Getenv("JWT_SECRET")
	tokenString, err := token.SignedString([]byte(secret))
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(model.Response{
			Message: "gagal membuat token",
			Error:   err.Error(),
		})
	}

	return c.JSON(model.Response{
		Message: "login berhasil",
		Data: model.LoginResponse{
			Token: tokenString,
			User:  *user,
		},
	})
}

// ChangePassword godoc
// @Summary Ubah password
// @Description Mengubah password user yang sedang login
// @Tags Auth
// @Accept json
// @Produce json
// @Param body body model.ChangePasswordRequest true "Request body"
// @Security BearerAuth
// @Success 200 {object} model.Response
// @Failure 400 {object} model.Response
// @Failure 401 {object} model.Response
// @Router /api/changepassword [put]
func ChangePassword(c *fiber.Ctx) error {
	userID := c.Locals("user_id").(uint)

	var req model.ChangePasswordRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(model.Response{
			Message: "payload tidak valid",
			Error:   err.Error(),
		})
	}

	if req.NewPassword == "" {
		return c.Status(fiber.StatusBadRequest).JSON(model.Response{
			Message: "password baru wajib diisi",
		})
	}

	// Validasi password kuat
	if err := ValidatePasswordComplexity(req.NewPassword); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(model.Response{
			Message: err.Error(),
		})
	}

	user, err := repository.FindUserByID(userID)
	if err != nil {
		return c.Status(fiber.StatusNotFound).JSON(model.Response{
			Message: "gagal mencari user",
			Error:   err.Error(),
		})
	}

	// Jika user sudah memiliki password manual, wajib verifikasi password lama.
	// Jika has_password == false (akun baru daftar via Google), boleh langsung buat password baru.
	if user.HasPassword {
		if req.OldPassword == "" {
			return c.Status(fiber.StatusBadRequest).JSON(model.Response{
				Message: "password lama wajib diisi",
			})
		}
		if err := bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(req.OldPassword)); err != nil {
			return c.Status(fiber.StatusUnauthorized).JSON(model.Response{
				Message: "password lama salah",
			})
		}
	}

	// Hash new password
	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(req.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(model.Response{
			Message: "gagal membuat hash password",
			Error:   err.Error(),
		})
	}

	if err := repository.UpdateUserPassword(user.ID, string(hashedPassword)); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(model.Response{
			Message: "gagal mengubah password",
			Error:   err.Error(),
		})
	}

	user.HasPassword = true

	return c.JSON(model.Response{
		Message: "password berhasil disimpan",
		Data:    user,
	})
}

// UpdateProfileName untuk mengubah nama profil pengguna (tersedia untuk semua role termasuk petugas dan pelapor)
// UpdateProfileName godoc
// @Summary Ubah nama profil
// @Description Mengubah nama user yang sedang login
// @Tags Profil
// @Accept json
// @Produce json
// @Param body body model.UpdateProfileNameRequest true "Request body"
// @Security BearerAuth
// @Success 200 {object} model.Response
// @Failure 400 {object} model.Response
// @Failure 401 {object} model.Response
// @Router /api/profile/name [put]
func UpdateProfileName(c *fiber.Ctx) error {
	userID := c.Locals("user_id").(uint)

	var req model.UpdateProfileNameRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(model.Response{
			Message: "payload tidak valid",
			Error:   err.Error(),
		})
	}

	req.Nama = strings.TrimSpace(req.Nama)
	if req.Nama == "" {
		return c.Status(fiber.StatusBadRequest).JSON(model.Response{
			Message: "nama tidak boleh kosong",
		})
	}

	if err := repository.UpdateUserName(userID, req.Nama); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(model.Response{
			Message: "gagal mengupdate nama profil",
			Error:   err.Error(),
		})
	}

	user, _ := repository.FindUserByID(userID)

	return c.JSON(model.Response{
		Message: "Nama profil berhasil diperbarui",
		Data:    user,
	})
}

// UpdateProfileEmail meminta verifikasi email pemulihan: OTP dikirim ke email yang diisi,
// dan email baru disimpan setelah OTP dikonfirmasi lewat VerifyProfileEmail
// UpdateProfileEmail godoc
// @Summary Kirim OTP verifikasi email
// @Description Mengirim OTP ke email pemulihan baru sebelum email disimpan
// @Tags Profil
// @Accept json
// @Produce json
// @Param body body model.UpdateProfileRequest true "Request body"
// @Security BearerAuth
// @Success 200 {object} model.Response
// @Failure 400 {object} model.Response
// @Failure 409 {object} model.Response
// @Failure 429 {object} model.Response
// @Router /api/profile/email [put]
func UpdateProfileEmail(c *fiber.Ctx) error {
	userID := c.Locals("user_id").(uint)

	var req model.UpdateProfileRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(model.Response{
			Message: "payload tidak valid",
			Error:   err.Error(),
		})
	}

	req.Email = strings.TrimSpace(req.Email)
	if req.Email == "" {
		return c.Status(fiber.StatusBadRequest).JSON(model.Response{
			Message: "email tidak boleh kosong",
		})
	}
	if addr, err := mail.ParseAddress(req.Email); err != nil || addr.Address != req.Email {
		return c.Status(fiber.StatusBadRequest).JSON(model.Response{
			Message: "format email tidak valid",
		})
	}

	user, err := repository.FindUserByID(userID)
	if err != nil || user == nil {
		return c.Status(fiber.StatusNotFound).JSON(model.Response{
			Message: "pengguna tidak ditemukan",
		})
	}
	if user.EmailVerified && strings.EqualFold(user.Email, req.Email) {
		return c.Status(fiber.StatusBadRequest).JSON(model.Response{
			Message: "email ini sudah terverifikasi",
		})
	}

	// Pastikan email belum dipakai akun lain
	existingUser, _ := repository.FindUserByIdentifier(req.Email)
	if existingUser != nil && existingUser.ID != userID {
		return c.Status(fiber.StatusConflict).JSON(model.Response{
			Message: "email sudah digunakan oleh akun lain",
		})
	}

	otp, wait, err := issueOTP(user, otpPurposeVerifyEmail, req.Email)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(model.Response{
			Message: "gagal membuat kode verifikasi",
		})
	}
	if wait > 0 {
		return c.Status(fiber.StatusTooManyRequests).JSON(model.Response{
			Message: waitMessage(wait),
		})
	}

	go func() {
		_ = email.SendEmailVerificationOTP(req.Email, user.Nama, otp)
	}()

	return c.JSON(model.Response{
		Message: fmt.Sprintf("Kode verifikasi telah dikirim ke %s. Masukkan kode tersebut untuk menyimpan email.", maskEmail(req.Email)),
		Data: fiber.Map{
			"email": maskEmail(req.Email),
		},
	})
}

// VerifyProfileEmail mengonfirmasi OTP verifikasi email lalu menyimpan email sebagai terverifikasi
// VerifyProfileEmail godoc
// @Summary Verifikasi email pemulihan
// @Description Memverifikasi OTP lalu menyimpan email pemulihan
// @Tags Profil
// @Accept json
// @Produce json
// @Param body body model.VerifyEmailRequest true "Request body"
// @Security BearerAuth
// @Success 200 {object} model.Response
// @Failure 400 {object} model.Response
// @Failure 429 {object} model.Response
// @Router /api/profile/email/verify [post]
func VerifyProfileEmail(c *fiber.Ctx) error {
	userID := c.Locals("user_id").(uint)

	var req model.VerifyEmailRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(model.Response{
			Message: "payload tidak valid",
			Error:   err.Error(),
		})
	}
	req.OTP = strings.TrimSpace(req.OTP)
	if req.OTP == "" {
		return c.Status(fiber.StatusBadRequest).JSON(model.Response{
			Message: "kode verifikasi wajib diisi",
		})
	}

	user, err := repository.FindUserByID(userID)
	if err != nil || user == nil {
		return c.Status(fiber.StatusNotFound).JSON(model.Response{
			Message: "pengguna tidak ditemukan",
		})
	}

	tok, status, msg := checkOTP(user, otpPurposeVerifyEmail, req.OTP)
	if tok == nil {
		return c.Status(status).JSON(model.Response{Message: msg})
	}

	// Cek ulang: email bisa saja sudah dipakai akun lain selama menunggu OTP
	existingUser, _ := repository.FindUserByIdentifier(tok.Email)
	if existingUser != nil && existingUser.ID != userID {
		return c.Status(fiber.StatusConflict).JSON(model.Response{
			Message: "email sudah digunakan oleh akun lain",
		})
	}

	if err := repository.SetVerifiedEmail(userID, tok.Email); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(model.Response{
			Message: "gagal menyimpan email pemulihan",
			Error:   err.Error(),
		})
	}

	user, _ = repository.FindUserByID(userID)

	return c.JSON(model.Response{
		Message: "email pemulihan berhasil diverifikasi",
		Data:    user,
	})
}

// ForgotPassword mengawali proses reset password dengan verifikasi dan pengiriman OTP
// ForgotPassword godoc
// @Summary Lupa password: minta OTP
// @Description Mengirim OTP reset password ke email terverifikasi (tidak berlaku untuk akun admin)
// @Tags Auth
// @Accept json
// @Produce json
// @Param body body model.ForgotPasswordRequest true "Request body"
// @Success 200 {object} model.Response
// @Failure 400 {object} model.Response
// @Failure 403 {object} model.Response
// @Failure 404 {object} model.Response
// @Failure 429 {object} model.Response
// @Router /api/forgot-password [post]
func ForgotPassword(c *fiber.Ctx) error {
	var req model.ForgotPasswordRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(model.Response{
			Message: "payload tidak valid",
			Error:   err.Error(),
		})
	}

	req.Identifier = strings.TrimSpace(req.Identifier)
	if req.Identifier == "" {
		return c.Status(fiber.StatusBadRequest).JSON(model.Response{
			Message: "masukkan username atau email Anda",
		})
	}

	user, err := repository.FindUserByIdentifier(req.Identifier)
	if err != nil || user == nil {
		return c.Status(fiber.StatusNotFound).JSON(model.Response{
			Message: "pengguna dengan username atau email tersebut tidak ditemukan",
		})
	}

	// Admin dikecualikan dari fitur lupa password via email
	if user.Role == "admin" {
		return c.Status(fiber.StatusForbidden).JSON(model.Response{
			Message: "Akun Admin tidak dapat menggunakan fitur lupa password via email. Silakan hubungi Admin Kampus.",
		})
	}

	// Cek apakah akun sudah mendaftarkan email
	if strings.TrimSpace(user.Email) == "" {
		return c.Status(fiber.StatusBadRequest).JSON(model.Response{
			Message: "Akun Anda belum memiliki email pemulihan terdaftar. Silakan hubungi Admin Kampus untuk melakukan reset password.",
		})
	}

	// OTP hanya dikirim ke email yang sudah dibuktikan milik pengguna
	if !user.EmailVerified {
		return c.Status(fiber.StatusBadRequest).JSON(model.Response{
			Message: "Email pemulihan Anda belum terverifikasi. Verifikasi email di halaman Profil atau hubungi Admin Kampus untuk melakukan reset password.",
		})
	}

	otp, wait, err := issueOTP(user, otpPurposeResetPassword, user.Email)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(model.Response{
			Message: "gagal membuat kode OTP",
		})
	}
	if wait > 0 {
		return c.Status(fiber.StatusTooManyRequests).JSON(model.Response{
			Message: waitMessage(wait),
		})
	}

	// Kirim email
	go func() {
		_ = email.SendOTP(user.Email, user.Nama, otp)
	}()

	return c.JSON(model.Response{
		Message: fmt.Sprintf("Kode OTP telah dikirimkan ke email %s. Silakan periksa kotak masuk atau spam.", maskEmail(user.Email)),
		Data: fiber.Map{
			"email": maskEmail(user.Email),
		},
	})
}

// VerifyOTP memverifikasi kecocokan OTP dan mengembalikan token sementara untuk reset password
// VerifyOTP godoc
// @Summary Lupa password: verifikasi OTP
// @Description Memverifikasi OTP dan mengembalikan reset_token berlaku 15 menit
// @Tags Auth
// @Accept json
// @Produce json
// @Param body body model.VerifyOTPRequest true "Request body"
// @Success 200 {object} model.Response
// @Failure 400 {object} model.Response
// @Failure 429 {object} model.Response
// @Router /api/verify-otp [post]
func VerifyOTP(c *fiber.Ctx) error {
	var req model.VerifyOTPRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(model.Response{
			Message: "payload tidak valid",
			Error:   err.Error(),
		})
	}

	req.Identifier = strings.TrimSpace(req.Identifier)
	req.OTP = strings.TrimSpace(req.OTP)

	if req.Identifier == "" || req.OTP == "" {
		return c.Status(fiber.StatusBadRequest).JSON(model.Response{
			Message: "identifier dan kode OTP wajib diisi",
		})
	}

	user, err := repository.FindUserByIdentifier(req.Identifier)
	if err != nil || user == nil {
		return c.Status(fiber.StatusNotFound).JSON(model.Response{
			Message: "pengguna tidak ditemukan",
		})
	}

	if tok, status, msg := checkOTP(user, otpPurposeResetPassword, req.OTP); tok == nil {
		return c.Status(status).JSON(model.Response{Message: msg})
	}

	// Buat token sementara (JWT 15 menit) untuk melakukan reset password
	claims := jwt.MapClaims{
		"user_id": user.ID,
		"type":    "reset_password_authorized",
		"exp":     time.Now().Add(15 * time.Minute).Unix(),
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	secret := os.Getenv("JWT_SECRET")
	tempToken, err := token.SignedString([]byte(secret))
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(model.Response{
			Message: "gagal membuat sesi reset password",
		})
	}

	return c.JSON(model.Response{
		Message: "verifikasi OTP berhasil",
		Data: fiber.Map{
			"reset_token": tempToken,
		},
	})
}

// ResetPassword mereset password baru menggunakan reset token yang sudah terverifikasi
// ResetPassword godoc
// @Summary Lupa password: simpan password baru
// @Description Menyimpan password baru menggunakan reset_token
// @Tags Auth
// @Accept json
// @Produce json
// @Param body body model.ResetPasswordRequest true "Request body"
// @Success 200 {object} model.Response
// @Failure 400 {object} model.Response
// @Failure 401 {object} model.Response
// @Router /api/reset-password [post]
func ResetPassword(c *fiber.Ctx) error {
	var req model.ResetPasswordRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(model.Response{
			Message: "payload tidak valid",
			Error:   err.Error(),
		})
	}

	if req.ResetToken == "" || req.NewPassword == "" {
		return c.Status(fiber.StatusBadRequest).JSON(model.Response{
			Message: "token dan password baru wajib diisi",
		})
	}

	// Validasi password kuat
	if err := ValidatePasswordComplexity(req.NewPassword); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(model.Response{
			Message: err.Error(),
		})
	}

	// Validasi JWT reset token
	secret := os.Getenv("JWT_SECRET")
	parsedToken, err := jwt.Parse(req.ResetToken, func(token *jwt.Token) (interface{}, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, errors.New("metode signing tidak valid")
		}
		return []byte(secret), nil
	})

	if err != nil || !parsedToken.Valid {
		return c.Status(fiber.StatusUnauthorized).JSON(model.Response{
			Message: "sesi reset password tidak valid atau sudah kedaluwarsa, silakan ulangi proses lupa password",
		})
	}

	claims, ok := parsedToken.Claims.(jwt.MapClaims)
	if !ok || claims["type"] != "reset_password_authorized" {
		return c.Status(fiber.StatusUnauthorized).JSON(model.Response{
			Message: "token tidak valid untuk reset password",
		})
	}

	userIDFloat, ok := claims["user_id"].(float64)
	if !ok {
		return c.Status(fiber.StatusUnauthorized).JSON(model.Response{
			Message: "identitas user tidak valid dalam token",
		})
	}
	userID := uint(userIDFloat)

	// Hash password baru
	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(req.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(model.Response{
			Message: "gagal mengenkripsi password",
		})
	}

	if err := repository.UpdateUserPassword(userID, string(hashedPassword)); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(model.Response{
			Message: "gagal menyimpan password baru",
			Error:   err.Error(),
		})
	}

	return c.JSON(model.Response{
		Message: "password berhasil direset! Silakan login dengan kata sandi baru Anda.",
	})
}

// GoogleLogin menangani autentikasi login via Google
// GoogleLogin godoc
// @Summary Login dengan Google
// @Description Memverifikasi access token Google (tokeninfo) lalu login atau membuat akun mahasiswa
// @Tags Auth
// @Accept json
// @Produce json
// @Param body body model.GoogleAuthRequest true "Request body"
// @Success 200 {object} model.Response
// @Failure 400 {object} model.Response
// @Failure 401 {object} model.Response
// @Router /api/auth/google [post]
func GoogleLogin(c *fiber.Ctx) error {
	var req model.GoogleAuthRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(model.Response{
			Message: "payload tidak valid",
			Error:   err.Error(),
		})
	}

	var email, nama string
	emailVerified := false // hanya true jika email dibuktikan oleh Google

	// Mode Simulasi (login tanpa token Google) HANYA aktif jika GOOGLE_LOGIN_SIMULASI=true di .env lokal.
	// Jangan pernah memasang variabel ini di Railway: tanpa token, email dari request langsung dipercaya.
	if req.Token == "" && req.Email != "" && os.Getenv("GOOGLE_LOGIN_SIMULASI") == "true" {
		email = strings.TrimSpace(req.Email)
		nama = strings.TrimSpace(req.Nama)
	} else {
		if req.Token == "" {
			return c.Status(fiber.StatusBadRequest).JSON(model.Response{
				Message: "token Google wajib disertakan",
			})
		}

		// Verifikasi access token ke Google; email diambil dari jawaban Google, bukan dari request
		client := &http.Client{Timeout: 10 * time.Second}
		resp, err := client.Get("https://oauth2.googleapis.com/tokeninfo?access_token=" + url.QueryEscape(req.Token))
		if err != nil {
			return c.Status(fiber.StatusBadGateway).JSON(model.Response{
				Message: "gagal menghubungi server Google",
			})
		}
		defer resp.Body.Close()

		var info struct {
			Aud           string `json:"aud"`
			Email         string `json:"email"`
			EmailVerified string `json:"email_verified"`
		}
		// aud harus sama dengan client ID SiLapor agar token milik aplikasi lain ditolak
		clientID := os.Getenv("GOOGLE_CLIENT_ID")
		if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&info) != nil ||
			clientID == "" || info.Aud != clientID || info.Email == "" || info.EmailVerified != "true" {
			return c.Status(fiber.StatusUnauthorized).JSON(model.Response{
				Message: "token Google tidak valid atau gagal diverifikasi",
			})
		}
		email = strings.TrimSpace(info.Email)
		nama = strings.TrimSpace(req.Nama) // hanya nama tampilan, tidak dipakai untuk otentikasi
		emailVerified = true
	}
	if nama == "" {
		nama = strings.Split(email, "@")[0]
	}

	// Cari apakah user dengan email tersebut sudah terdaftar
	user, _ := repository.FindUserByIdentifier(email)
	if user == nil {
		// Tentukan username: ambil nama pengguna (bukan email agar tidak kepanjangan)
		candidateUsername := strings.TrimSpace(nama)
		if candidateUsername == "" {
			candidateUsername = strings.Split(email, "@")[0]
		}

		// Pastikan username unik di database
		finalUsername := candidateUsername
		counter := 1
		for {
			existing, _ := repository.FindUserByUsername(finalUsername)
			if existing == nil {
				break
			}
			counter++
			finalUsername = fmt.Sprintf("%s%d", candidateUsername, counter)
		}

		// User belum ada -> Otomatis buat akun baru di database tanpa perlu ngetik apa pun!
		// Password digenerate secara acak di server untuk menjaga integritas database
		randomBytes := make([]byte, 16)
		_, _ = rand.Read(randomBytes)
		randomPassword := hex.EncodeToString(randomBytes) + "!Aa1"

		hashedPassword, err := bcrypt.GenerateFromPassword([]byte(randomPassword), bcrypt.DefaultCost)
		if err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(model.Response{
				Message: "gagal memproses akun Google baru",
			})
		}

		newUser := model.User{
			Nama:          nama,
			Username:      finalUsername, // Mengambil nama pengguna agar username tidak kepanjangan
			Email:         email,
			Password:      string(hashedPassword),
			HasPassword:   false,
			EmailVerified: emailVerified,
			Role:          "mahasiswa",
		}

		if err := repository.CreateUser(&newUser); err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(model.Response{
				Message: "gagal mendaftarkan akun Google baru",
				Error:   err.Error(),
			})
		}
		// Pastikan has_password tersimpan false (mengatasi default:true pada GORM saat Create)
		_ = repository.UpdateUserHasPassword(newUser.ID, false)
		newUser.HasPassword = false
		user = &newUser
	} else if emailVerified && !user.EmailVerified && strings.EqualFold(user.Email, email) {
		// Google sudah membuktikan email ini milik pengguna, jadi tandai terverifikasi agar lupa password bisa dipakai
		if err := repository.SetVerifiedEmail(user.ID, user.Email); err == nil {
			user.EmailVerified = true
		}
	}

	// Buat token JWT SiLapor dan langsung login (ZERO TYPING)
	claims := jwt.MapClaims{
		"user_id":  user.ID,
		"username": user.Username,
		"role":     user.Role,
		"exp":      time.Now().Add(24 * time.Hour).Unix(),
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	secret := os.Getenv("JWT_SECRET")
	tokenString, err := token.SignedString([]byte(secret))
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(model.Response{
			Message: "gagal membuat token login",
			Error:   err.Error(),
		})
	}

	return c.JSON(model.Response{
		Message: "login berhasil",
		Data: fiber.Map{
			"token": tokenString,
			"user":  *user,
		},
	})
}
