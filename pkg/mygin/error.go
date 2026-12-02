package mygin

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/railzen/beacon/model"
	"github.com/railzen/beacon/service/singleton"
)

type ErrInfo struct {
	Code  int
	Title string
	Msg   string
	Link  string
	Btn   string
}

func ShowErrorPage(c *gin.Context, i ErrInfo, isPage bool) {
	code := i.Code
	if code < http.StatusBadRequest {
		code = http.StatusInternalServerError
	}
	if isPage {
		c.HTML(code, "dashboard-"+singleton.Conf.Site.DashboardTheme+"/error", CommonEnvironment(c, gin.H{
			"Code":  code,
			"Title": i.Title,
			"Msg":   i.Msg,
			"Link":  i.Link,
			"Btn":   i.Btn,
		}))
	} else {
		c.JSON(code, model.Response{
			Code:    code,
			Message: i.Msg,
		})
	}
	c.Abort()
}
