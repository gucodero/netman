package datasource

type taskLocalRow struct {
	ID       int64
	Title    string
	Done     bool
	Priority string
	Tags     []string
}
