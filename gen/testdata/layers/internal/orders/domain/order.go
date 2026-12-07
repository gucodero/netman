package domain

import (
	. "database/sql"
	_ "example.com/app/internal/customers/domain/value"
	_ "example.com/app/internal/platform/clock"
	_ "github.com/gucodero/tagman"
	http "net/http"
)

var _ http.Client
var _ DB

type Order struct {
	ID   int    `json:"id" db:"id" xml:"id"`
	Name string `note:"mentions json and db"`
}
