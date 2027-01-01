package controller

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/InfinRatio/a1o-platform/model"
	"github.com/gin-gonic/gin"
)

type importConfigurationRequest struct {
	Snapshot        model.ConfigurationSnapshot `json:"snapshot"`
	IncludeChannels bool                        `json:"include_channels"`
	Revision        string                      `json:"revision,omitempty"`
	Confirm         bool                        `json:"confirm,omitempty"`
}

func decodeConfiguration(c *gin.Context) (importConfigurationRequest, bool) {
	var input importConfigurationRequest
	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 2<<20))
	decoder.DisallowUnknownFields()
	err := decoder.Decode(&input)
	if err == nil {
		var extra any
		if decoder.Decode(&extra) != io.EOF {
			err = io.ErrUnexpectedEOF
		}
	}
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid configuration JSON or size limit exceeded"})
		return input, false
	}
	return input, true
}
func ExportConfigurationSnapshot(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	snapshot, err := model.ExportConfiguration()
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": snapshot})
}
func PreviewConfigurationSnapshot(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	input, ok := decodeConfiguration(c)
	if !ok {
		return
	}
	preview, err := model.PreviewConfiguration(input.Snapshot, input.IncludeChannels)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": preview})
}
func ApplyConfigurationSnapshot(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	input, ok := decodeConfiguration(c)
	if !ok {
		return
	}
	if !input.Confirm || input.Revision == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "preview and explicit confirmation required"})
		return
	}
	result, err := model.ApplyConfiguration(input.Snapshot, input.IncludeChannels, input.Revision)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": result})
}
