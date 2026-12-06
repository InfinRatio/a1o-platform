package controller

import (
	billingratio "github.com/InfinRatio/a1o-platform/relay/billing/ratio"
	"github.com/gin-gonic/gin"
	"net/http"
)

func GetGroups(c *gin.Context) {
	groupNames := billingratio.GroupRatioNames()
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    groupNames,
	})
}
