package domain

import "strings"

// Greeting holds the message for a recipient.
type Greeting struct {
	Message string
}

// Uppercase returns a greeting with its message in uppercase.
func (g Greeting) Uppercase() Greeting {
	g.Message = strings.ToUpper(g.Message)
	return g
}
