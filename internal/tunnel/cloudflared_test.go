package tunnel

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"
)

// zstdOf 模拟 scripts/pack-engine.mjs 的产物：帧头带解压后大小的 zstd 数据。
// klauspost 对很小的输入不写大小，测试数据要给到几 KB 以上。
func zstdOf(t *testing.T, raw []byte) []byte {
	t.Helper()
	enc, err := zstd.NewWriter(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer enc.Close()
	return enc.EncodeAll(raw, nil)
}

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

	fake := bytes.Repeat([]byte("fake-engine "), 1000)
	SetEmbedded(zstdOf(t, fake))
	SetSidecar("")
	if !IsEmbedded() || IsBundled() {
		t.Fatal("内嵌了但没用上：embedded=true、bundled=false")
	}
	if n := EmbeddedSize(); n == nil || *n != uint64(len(fake)) {
		t.Fatal("内嵌了就该报得出解压后的体积")
	}
}

func Test释放内嵌引擎体积一致时跳过重写(t *testing.T) {
	defer SetEmbedded(nil)
	dir := t.TempDir()
	raw := bytes.Repeat([]byte("fake-engine "), 1000)
	SetEmbedded(zstdOf(t, raw))
	p, err := ExtractEmbedded(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(p); !bytes.Equal(got, raw) {
		t.Fatal("释放出来的应是解压后的原始二进制")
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

func Test内嵌数据损坏时报错且不留半个引擎(t *testing.T) {
	defer SetEmbedded(nil)
	dir := t.TempDir()
	good := zstdOf(t, bytes.Repeat([]byte("fake-engine "), 1000))
	// 帧头完好、正文截断：大小读得出，解压到一半失败
	SetEmbedded(good[:len(good)/2])
	if _, err := ExtractEmbedded(dir); err == nil {
		t.Fatal("数据损坏应报错")
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Fatalf("失败后不应留下文件：%v", entries)
	}
}

func Test超时文案中的秒数与实际超时一致(t *testing.T) {
	msg := (&Error{Kind: ErrURLTimeout, Secs: URLTimeoutSecs}).Error()
	if !strings.Contains(msg, strconv.Itoa(URLTimeoutSecs)) {
		t.Fatalf("超时提示应包含实际秒数，实际为：%s", msg)
	}
}

// Named Tunnel 不打印链接：以 "Registered tunnel connection" 为就绪信号，链接由主机名拼出；
// 运行 Token 经环境变量传入，没有它假引擎会直接退出。
func TestSpawnNamed以连接注册为就绪且Token走环境变量(t *testing.T) {
	sp, err := fakeProvider{}.SpawnNamed(context.Background(), "run-token", "demo.example.com")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { sp.Cmd.Process.Kill(); sp.Cmd.Wait() }()
	if sp.PublicURL != "https://demo.example.com" {
		t.Fatalf("链接应由主机名拼出，得到 %q", sp.PublicURL)
	}
	if sp.MetricsPort != 55217 {
		t.Fatalf("应顺带解析出指标端口，得到 %d", sp.MetricsPort)
	}
	for _, a := range sp.Cmd.Args {
		if strings.Contains(a, "run-token") {
			t.Fatal("Token 不得出现在命令行参数里")
		}
	}

	if _, err := (fakeProvider{}).SpawnNamed(context.Background(), "", "demo.example.com"); KindOf(err) != ErrSpawnFailed ||
		!strings.Contains(err.Error(), "未能连上隧道") {
		t.Fatalf("没有 Token 时应报连不上：%v", err)
	}
}
