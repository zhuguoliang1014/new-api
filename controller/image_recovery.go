package controller

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

// ImageRecoveryAvailable runs after ordinary read-only key authentication.
// Recovery never enters channel routing, request billing or generation.
func ImageRecoveryAvailable(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	if imageStudioTasks == nil {
		c.AbortWithStatus(http.StatusServiceUnavailable)
		return
	}
	c.Next()
}

func ListImageRecoveryResults(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"success": true, "data": imageStudioTasks.ListAPIResults(c.GetInt("id"), c.GetInt("token_id"))})
}

func GetImageRecoveryResult(c *gin.Context) {
	task, err := imageStudioTasks.GetAPIResult(c.GetInt("id"), c.GetInt("token_id"), c.Param("id"))
	if err != nil {
		c.Status(http.StatusNotFound)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": task})
}

func DownloadImageRecoveryResponse(c *gin.Context) {
	file, contentType, err := imageStudioTasks.APIResultResponse(c.GetInt("id"), c.GetInt("token_id"), c.Param("id"))
	if err != nil {
		c.Status(http.StatusNotFound)
		return
	}
	defer file.Close()
	c.Header("Content-Type", contentType)
	c.Header("X-Content-Type-Options", "nosniff")
	http.ServeContent(c.Writer, c.Request, "response.json", time.Time{}, file)
}

func DownloadImageRecoveryImage(c *gin.Context) {
	if _, err := imageStudioTasks.GetAPIResult(c.GetInt("id"), c.GetInt("token_id"), c.Param("id")); err != nil {
		c.Status(http.StatusNotFound)
		return
	}
	DownloadImageStudioImage(c)
}
