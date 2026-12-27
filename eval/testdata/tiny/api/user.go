package api

type User struct {
	Name string
}

func NormalizeUser(name string) User {
	return User{Name: name}
}
