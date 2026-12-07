package domain

import _ "net/http/httptest"

type TestModel struct {
	ID int `db:"id"`
}
