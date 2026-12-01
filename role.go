package main

type Role string

const (
	RoleUser  Role = "user"
	RoleAdmin Role = "admin"
)

func getUserRole(userID int64, adminID int64) Role {
	if userID == adminID {
		return RoleAdmin
	}

	return RoleUser
}
