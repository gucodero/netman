package api

// Task es una tarea de la lista.
type Task struct {
	ID       int64    `json:"id"`
	Title    string   `json:"title"`
	Done     bool     `json:"done"`
	Priority string   `json:"priority"`
	Tags     []string `json:"tags,omitempty"`
}

// ListTasksIn son los filtros de List: cada campo dice de dónde sale y, con
// validate, qué valores acepta.
type ListTasksIn struct {
	Done  bool     `query:"done"`                             // ?done=true: las completadas; sin él, las pendientes
	Tags  []string `query:"tag"`                              // ?tag=a&tag=b: las que tienen todas esas etiquetas
	Limit int      `header:"X-Limit" validate:"min=0,max=50"` // cuántas como máximo; 0 es todas
}

// GetTaskIn lee el id del path: el campo con path:"id" es el {id} de la ruta.
type GetTaskIn struct {
	ID int64 `path:"id" validate:"min=1"`
}

// CreateTaskIn es la petición de Create: el campo Body siempre es el JSON
// del cuerpo.
type CreateTaskIn struct {
	Body CreateTaskBody
}

// CreateTaskBody es la tarea nueva.
type CreateTaskBody struct {
	Title    string   `json:"title" validate:"required,max=100"`
	Priority string   `json:"priority" validate:"omitempty,oneof=low normal high"` // "normal" si no viene
	Tags     []string `json:"tags" validate:"max=5,dive,required,max=20"`          // dive: lo que sigue vale para cada etiqueta
}

// UpdateTaskIn junta el id del path y el cuerpo.
type UpdateTaskIn struct {
	ID   int64 `path:"id" validate:"min=1"`
	Body UpdateTaskBody
}

// UpdateTaskBody tiene punteros: un campo que no viene en el JSON queda en
// nil, y la tarea lo conserva. Las reglas valen para lo que apuntan, cuando
// viene.
type UpdateTaskBody struct {
	Title    *string `json:"title" validate:"min=1,max=100"`
	Done     *bool   `json:"done"`
	Priority *string `json:"priority" validate:"oneof=low normal high"`
}

// DeleteTaskIn es la petición de Delete: DELETE no lleva cuerpo.
type DeleteTaskIn struct {
	ID int64 `path:"id" validate:"min=1"`
}
