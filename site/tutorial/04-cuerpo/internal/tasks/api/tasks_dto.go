package api

// Task es una tarea de la lista.
type Task struct {
	ID       int64    `json:"id"`
	Title    string   `json:"title"`
	Done     bool     `json:"done"`
	Priority string   `json:"priority"`
	Tags     []string `json:"tags,omitempty"`
}

// ListTasksIn son los filtros de List: cada campo dice de dónde sale.
type ListTasksIn struct {
	Done  bool     `query:"done"`     // ?done=true: las completadas; sin él, las pendientes
	Tags  []string `query:"tag"`      // ?tag=a&tag=b: las que tienen todas esas etiquetas
	Limit int      `header:"X-Limit"` // cuántas como máximo; 0 es todas
}

// GetTaskIn lee el id del path: el campo con path:"id" es el {id} de la ruta.
type GetTaskIn struct {
	ID int64 `path:"id"`
}

// CreateTaskIn es la petición de Create: el campo Body siempre es el JSON
// del cuerpo.
type CreateTaskIn struct {
	Body CreateTaskBody
}

// CreateTaskBody es la tarea nueva.
type CreateTaskBody struct {
	Title    string   `json:"title"`
	Priority string   `json:"priority"` // "normal" si no viene
	Tags     []string `json:"tags"`
}

// UpdateTaskIn junta el id del path y el cuerpo.
type UpdateTaskIn struct {
	ID   int64 `path:"id"`
	Body UpdateTaskBody
}

// UpdateTaskBody tiene punteros: un campo que no viene en el JSON queda en
// nil, y la tarea lo conserva.
type UpdateTaskBody struct {
	Title    *string `json:"title"`
	Done     *bool   `json:"done"`
	Priority *string `json:"priority"`
}

// DeleteTaskIn es la petición de Delete: DELETE no lleva cuerpo.
type DeleteTaskIn struct {
	ID int64 `path:"id"`
}
