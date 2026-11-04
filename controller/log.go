package controller

import (
	"log"

	"github.com/gin-gonic/gin"
)

func logAIFailure(c *gin.Context, err error) {
	log.Printf("[ai] %s %s failed: %v", c.Request.Method, c.Request.URL.Path, err)
}
