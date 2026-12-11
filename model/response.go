package model

// Response adalah format standar semua response API
// Semua endpoint mengembalikan JSON dengan format ini
type Response struct {
	Message string      `json:"message" example:"Detail pesan dari server"`
	Data    interface{} `json:"data,omitempty"`
	Error   string      `json:"error,omitempty" example:"Detail error jika ada"`
}
