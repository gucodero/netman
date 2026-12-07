package api

// Task es una tarea de la lista.
type Task struct {
	ID       int64    `json:"id"`
	Title    string   `json:"title"`
	Done     bool     `json:"done"`
	Priority string   `json:"priority"`
	Tags     []string `json:"tags,omitempty"`
}
