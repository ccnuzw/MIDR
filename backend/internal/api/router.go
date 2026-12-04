package api

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

type Check func(context.Context) error

func Router(checks map[string]Check) http.Handler {
	return NewPlatformRouter(checks, nil)
}

func NewPlatformRouter(checks map[string]Check, platform *Platform) http.Handler {
	router := gin.New()
	router.SetTrustedProxies(nil)
	router.Use(gin.Recovery())
	router.GET("/api/healthz", func(request *gin.Context) {
		request.JSON(http.StatusOK, gin.H{"status": "ok"})
	})
	router.GET("/api/readyz", func(request *gin.Context) {
		status := http.StatusOK
		results := make(map[string]string, len(checks))
		for name, check := range checks {
			ctx, cancel := context.WithTimeout(request.Request.Context(), 2*time.Second)
			err := check(ctx)
			cancel()
			if err != nil {
				status = http.StatusServiceUnavailable
				results[name] = "unavailable"
				continue
			}
			results[name] = "ok"
		}
		state := "ok"
		if status != http.StatusOK {
			state = "unavailable"
		}
		request.JSON(status, gin.H{"status": state, "services": results})
	})
	if platform != nil {
		routes := router.Group("/api/v1")
		platform.registerAccounts(routes)
		if platform.Members != nil {
			platform.registerMembers(routes)
		}
		if platform.Models != nil {
			platform.registerModels(routes)
		}
		if platform.Media != nil {
			platform.registerMedia(routes)
		}
		if platform.Agent != nil && platform.Models != nil {
			platform.registerAgent(router, routes)
		}
	}
	return router
}

func HTTPHealth(baseURL string) Check {
	client := &http.Client{Timeout: 2 * time.Second}
	return func(ctx context.Context) error {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(baseURL, "/")+"/healthz", nil)
		if err != nil {
			return err
		}
		response, err := client.Do(request)
		if err != nil {
			return err
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			return fmt.Errorf("agent returned %d", response.StatusCode)
		}
		return nil
	}
}
