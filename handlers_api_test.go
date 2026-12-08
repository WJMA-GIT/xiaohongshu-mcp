package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
	logrustest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	xherrs "github.com/xpzouying/xiaohongshu-mcp/errors"
	"github.com/xpzouying/xiaohongshu-mcp/xiaohongshu"
)

// respondError 是全仓库共用的错误出口。分级只是一行 if，改回去编译和其他单测
// 都不会报错，但鉴权开启后被扫描器打的 401 会重新刷满 ERROR。
func TestRespondErrorLogLevel(t *testing.T) {
	tests := []struct {
		name       string
		statusCode int
		wantLevel  logrus.Level
	}{
		{name: "401 记为 warning", statusCode: http.StatusUnauthorized, wantLevel: logrus.WarnLevel},
		{name: "400 记为 warning", statusCode: http.StatusBadRequest, wantLevel: logrus.WarnLevel},
		{name: "500 记为 error", statusCode: http.StatusInternalServerError, wantLevel: logrus.ErrorLevel},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			hook := logrustest.NewGlobal()
			defer hook.Reset()

			gin.SetMode(gin.TestMode)
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/login/status", nil)

			respondError(c, tt.statusCode, "CODE", "消息", nil)

			require.Len(t, hook.Entries, 1)
			assert.Equal(t, tt.wantLevel, hook.LastEntry().Level)
		})
	}
}

// 搜索/评论共用这个出口：包装过的安全验证、登录失效和按钮遮挡错误必须
// 保留语义，不能重新塌缩成 500，否则上层评论机会继续逐词撞风控。
func TestRespondServiceErrorPreservesActionableErrors(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
	}{
		{
			name:       "搜索等待错误中的安全验证",
			err:        fmt.Errorf("等待搜索结果失败: %w", xherrs.ErrVerificationRequired),
			wantStatus: http.StatusConflict,
			wantCode:   "VERIFICATION_REQUIRED",
		},
		{
			name:       "登录失效",
			err:        fmt.Errorf("检查页面: %w", xherrs.ErrLoginRequired),
			wantStatus: http.StatusUnauthorized,
			wantCode:   "LOGIN_REQUIRED",
		},
		{
			name:       "提交按钮被遮挡",
			err:        fmt.Errorf("点击提交按钮失败: %w", xiaohongshu.ErrSubmitButtonOccluded),
			wantStatus: http.StatusConflict,
			wantCode:   "SUBMIT_BUTTON_OCCLUDED",
		},
		{
			name:       "普通故障保持原契约",
			err:        fmt.Errorf("普通网络错误"),
			wantStatus: http.StatusInternalServerError,
			wantCode:   "SEARCH_FEEDS_FAILED",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/feeds/search", nil)

			respondServiceError(c, "SEARCH_FEEDS_FAILED", "搜索Feeds失败", tt.err)

			var response ErrorResponse
			require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &response))
			assert.Equal(t, tt.wantStatus, recorder.Code)
			assert.Equal(t, tt.wantCode, response.Code)
			assert.Equal(t, tt.err.Error(), response.Details)
		})
	}
}
