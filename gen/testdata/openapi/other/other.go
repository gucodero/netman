// Package other has a type named as one of api.
package other

// Item identifies a record in another inventory.
type Item struct {
	// Code is the external identifier.
	Code string `json:"code"`
}
