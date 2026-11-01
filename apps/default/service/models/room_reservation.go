package models

import (
	"time"

	"github.com/pitabwire/frame/v3/data"
)

// RoomReservation holds a chat room for one in-flight CreatePool: it is taken
// in the database before createPool is sent, so two concurrent requests for
// one room cannot both send, and released once the pool row (or a failure)
// settles the outcome. ExpiresAt bounds a reservation a crash left behind.
type RoomReservation struct {
	data.BaseModel
	RoomRef   string `gorm:"type:varchar(120);uniqueIndex:idx_room_reservation_ref"`
	ProfileID string `gorm:"type:varchar(50)"`
	ExpiresAt time.Time
}

// TableName returns the database table name for RoomReservation.
func (*RoomReservation) TableName() string { return "room_reservations" }
