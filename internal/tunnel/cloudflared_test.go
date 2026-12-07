package tunnel

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func Test能从日志行中提取链接(t *testing.T) {
	line := "2026-09-10T04:00:00Z INF |  https://fuzzy-panda-quick-test.trycloudflare.com  |"
	if got := urlRe.FindString(line); got != "https://fuzzy-panda-quick-test.trycloudflare.com" {
		t.Fatalf("got %q", got)
	}
}

func Test忽略无关链接(t *testing.T) {
	if urlRe.FindString("INF See https://developers.cloudflare.com/argo-tunnel for docs") != "" {
		t.Fatal("不应匹配")
	}
}

func Test未登记路径时回退到PATH(t *testing.T) {
	SetSidecar("")
	if program() != "cloudflared" || IsBundled() {
		t.Fatal("未登记时必须回退到 PATH 上的命令")
	}
}

func Test不存在的路径不会被采纳(t *testing.T) {
	SetSidecar(filepath.Join(t.TempDir(), "definitely-not-here", "cloudflared.exe"))
	defer SetSidecar("")
	if IsBundled() {
		t.Fatal("不存在的路径应等价于不登记")
	}
}

func Test内嵌与本次是否用上是两回事(t *testing.T) {
	// 界面要靠这两个字段区分「轻量版本来就没内嵌」和「内嵌了但释放失败」，
	// 它们必须各自独立。
	defer SetEmbedded(nil)
	defer SetSidecar("")

	SetEmbedded(nil)
	if IsEmbedded() || EmbeddedSize() != nil {
		t.Fatal("没内嵌就该是 nil")
	}

	SetEmbedded([]byte("fake-engine"))
	SetSidecar("")
	if !IsEmbedded() || IsBundled() {
		t.Fatal("内嵌了但没用上：embedded=true、bundled=false")
	}
	if n := EmbeddedSize(); n == nil || *n != uint64(len("fake-engine")) {
		t.Fatal("内嵌了就该报得出体积")
	}
}

func Test释放内嵌引擎体积一致时跳过重写(t *testing.T) {
	defer SetEmbedded(nil)
	dir := t.TempDir()
	SetEmbedded([]byte("fake-engine"))
	p, err := ExtractEmbedded(dir)
	if err != nil {
		t.Fatal(err)
	}
	st1, _ := os.Stat(p)
	p2, err := ExtractEmbedded(dir)
	if err != nil || p2 != p {
		t.Fatal(err)
	}
	st2, _ := os.Stat(p)
	if !st1.ModTime().Equal(st2.ModTime()) {
		t.Fatal("体积一致时不应重写")
	}
	SetEmbedded(nil)
	if _, err := ExtractEmbedded(dir); err == nil {
		t.Fatal("没有内嵌时应报错")
	}
}

func Test超时文案中的秒数与实际超时一致(t *testing.T) {
	msg := (&Error{Kind: ErrURLTimeout, Secs: URLTimeoutSecs}).Error()
	if !strings.Contains(msg, strconv.Itoa(URLTimeoutSecs)) {
		t.Fatalf("超时提示应包含实际秒数，实际为：%s", msg)
	}
}
