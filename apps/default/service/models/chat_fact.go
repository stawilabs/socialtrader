package models

import (
	"time"

	"github.com/pitabwire/frame/v3/data"
)

// ChatFact is the inbox of chat.room.event.published facts the chat link
// consumed, keyed by the chat event id so a redelivery is handled once.
type ChatFact struct {
	data.BaseModel
	EventID     string `gorm:"type:varchar(50);uniqueIndex:idx_chat_fact_event"`
	RoomID      string `gorm:"type:varchar(50);index"`
	PoolAddress string `gorm:"type:varchar(42);index"`
	Action      string `gorm:"type:varchar(64)"`
	ReceivedAt  time.Time
	Handled     bool
	LastError   string `gorm:"type:text"`
}

// TableName returns the database table name for ChatFact.
func (*ChatFact) TableName() string { return "chat_facts" }
