package middleware

import (
	"context"
	"encoding/json"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"net/http"
	"net/url"
	"time"

	"github.com/D1sordxr/arcane-chat-backend/internal/domain/core/user/vo"
)

const (
	host = "api:8080"
	path = "/user/chat-ids/"
)

type AuthAsClient struct {
	httpClient *http.Client
	timeout    time.Duration
}

func NewAuthAsClient() *AuthAsClient {
	return &AuthAsClient{
		httpClient: http.DefaultClient,
		timeout:    time.Second * 2,
	}
}

func (a *AuthAsClient) Auth() gin.HandlerFunc { // TODO: add and change localhost -> cfg.authHost
	return func(ctx *gin.Context) {
		userID := ctx.Param("id")

		if err := uuid.Validate(userID); err != nil {
			ctx.JSON(http.StatusBadRequest, gin.H{"error": "invalid user id cookie"})
			ctx.Abort()
			return
		}

		authURL := url.URL{
			Scheme: "http",
			Host:   host,
			Path:   path + userID,
		}

		req, err := http.NewRequest(
			http.MethodGet,
			authURL.String(),
			nil,
		)
		if err != nil {
			ctx.JSON(http.StatusInternalServerError, gin.H{"error": "failed to create request"})
			ctx.Abort()
			return
		}

		authCtx, cancel := context.WithTimeout(ctx.Request.Context(), a.timeout)
		defer cancel()
		req = req.WithContext(authCtx)

		resp, err := a.httpClient.Do(req)
		if err != nil {
			ctx.JSON(http.StatusBadGateway, gin.H{"error": "auth service unavailable: " + err.Error()})
			ctx.Abort()
			return
		}
		defer func() { _ = resp.Body.Close() }()

		if resp.StatusCode != http.StatusOK {
			ctx.JSON(resp.StatusCode, gin.H{"error": "auth failed"})
			ctx.Abort()
			return
		}

		var authResp struct {
			ChatIDs []string `json:"chat_ids"`
		}
		if err = json.NewDecoder(resp.Body).Decode(&authResp); err != nil {
			ctx.JSON(http.StatusInternalServerError, gin.H{"error": "failed to decode response"})
			ctx.Abort()
			return
		}

		ctx.Set(string(vo.UserIDKey), userID)
		ctx.Set(string(vo.ChatIDsKey), authResp.ChatIDs)
		ctx.Next()
	}
}
