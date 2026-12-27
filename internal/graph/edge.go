package graph

type Edge struct {
	From string
	To   string
}

type Route struct {
	When      string
	Otherwise bool
	To        string
}
