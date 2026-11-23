package cloudflare

import (
	"github.com/railzen/beacon/model"
	"github.com/railzen/beacon/service/singleton"
)

type UserInfo struct {
	Sub    string   `json:"sub"`
	Email  string   `json:"email"`
	Name   string   `json:"name"`
	Groups []string `json:"groups"`
}

func (u UserInfo) MapToBeaconUser() model.User {
	var user model.User
	singleton.DB.Where("login = ?", u.Sub).First(&user)
	user.Login = u.Sub
	user.Email = u.Email
	user.Name = u.Name
	user.SuperAdmin = false
	return user
}
