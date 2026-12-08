//go:build integration

package xiaohongshu

import (
	"net"
	"os"
	"os/exec"
	"strconv"
	"testing"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/launcher"
	"github.com/stretchr/testify/require"
)

// 内置 Chromium 在 Windows 下要求显式 user-data-dir；直接启动固定调试端口，
// 比 launcher 的 stderr 解析更稳。页面操作仍全部通过 go-rod。
func newCommentFixtureBrowser(t *testing.T) *rod.Browser {
	t.Helper()
	bin := os.Getenv("XHS_TEST_BROWSER")
	if bin == "" {
		t.Skip("可用 XHS_TEST_BROWSER 指定本地 Chromium 路径")
	}

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	port := listener.Addr().(*net.TCPAddr).Port
	require.NoError(t, listener.Close())

	cmd := exec.Command(bin,
		"--headless", "--no-sandbox", "--disable-gpu",
		"--remote-debugging-port="+strconv.Itoa(port),
		"--user-data-dir="+t.TempDir(),
		"about:blank",
	)
	require.NoError(t, cmd.Start())
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	})

	var controlURL string
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		controlURL, err = launcher.ResolveURL(strconv.Itoa(port))
		if err == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	require.NoError(t, err, "等待 Chromium 调试端口")

	b := rod.New().ControlURL(controlURL).NoDefaultDevice()
	require.NoError(t, b.Connect())
	t.Cleanup(func() { _ = b.Close() })
	return b
}

// 本地 DOM 回归：按钮在首屏下方时先滚动再点击；被固定浮层遮挡时必须快速失败，
// 不能回到旧的 WaitInteractable 静默等满页面 60s 的行为。
func TestClickCommentSubmitHandlesBelowFoldAndOverlay(t *testing.T) {
	b := newCommentFixtureBrowser(t)
	page := b.MustPage().Timeout(15 * time.Second)
	t.Cleanup(func() { _ = page.Close() })

	t.Run("首屏下方按钮滚动后成功点击", func(t *testing.T) {
		page.MustSetDocumentContent(`
			<div style="height: 2000px"></div>
			<button id="submit" onclick="window.submitted = true">提交</button>`)
		button := page.MustElement("#submit")

		require.NoError(t, clickCommentSubmit(button))
		require.True(t, page.MustEval(`() => window.submitted === true`).Bool())
	})

	t.Run("浮层遮挡返回可识别错误", func(t *testing.T) {
		page.MustSetDocumentContent(`
			<script>window.submitted = false</script>
			<button id="submit" onclick="window.submitted = true">提交</button>
			<div style="position:fixed;inset:0;z-index:100;background:white"></div>`)
		button := page.MustElement("#submit")
		start := time.Now()

		err := clickCommentSubmit(button)

		require.ErrorIs(t, err, ErrSubmitButtonOccluded)
		require.Less(t, time.Since(start), 12*time.Second)
		require.NotEqual(t, true, page.MustEval(`() => window.submitted`).Bool())
	})
}
