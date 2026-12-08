package pipeline

import "testing"

// TestUndefinedConstructor checks which errors of tagman make netman ask
// newman for the errors of newman.yaml.
func TestUndefinedConstructor(t *testing.T) {
	for msg, want := range map[string]bool{
		"undefined: NewUsersController":                   true,
		"undefined: users.NewUsersController":             true,
		"undefined: newHealthController":                  true,
		"undefined: u.New (but have NewController)":       true,
		"undefined: users.Repository":                     false,
		"undefined: renew":                                false,
		"undefined: Newton.x":                             false,
		"NewUsersController redeclared in this block":     false,
		"c.New undefined (type C has no field or method)": false,
		"": false,
	} {
		if got := undefinedConstructor(msg); got != want {
			t.Errorf("undefinedConstructor(%q) = %v, want %v", msg, got, want)
		}
	}
}
