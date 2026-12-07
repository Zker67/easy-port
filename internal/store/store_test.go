package store

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func ptr[T any](v T) *T { return &v }

func Test首次运行无文件时返回默认值且不告警(t *testing.T) {
	s := InDir(t.TempDir())
	st, warning := s.Load()
	if st.Version != Version || len(st.Tunnels) != 0 || st.TotalCreated != 0 {
		t.Fatalf("不是默认值：%+v", st)
	}
	if warning != "" {
		t.Fatalf("首次运行不应告警：%s", warning)
	}
}

func Test保存后能原样读回(t *testing.T) {
	s := InDir(t.TempDir())
	st := State{
		Version:      Version,
		TotalCreated: 7,
		Tunnels: []Tunnel{
			{
				Port: 3000, Label: ptr("dev"), AutoStart: true,
				Site: &SiteInfo{Title: ptr("我的开发服务器"), Icon: ptr("data:image/png;base64,iVBORw0KGgo=")},
				Tags: []string{"前端", "常用"},
			},
			{Port: 8080, Tags: []string{}},
		},
	}
	if err := s.Save(st); err != nil {
		t.Fatal(err)
	}
	loaded, warning := s.Load()
	if warning != "" {
		t.Fatal(warning)
	}
	if loaded.TotalCreated != 7 || !reflect.DeepEqual(loaded.Tunnels, st.Tunnels) {
		t.Fatalf("读回不一致：%+v", loaded)
	}
}

func Test覆盖保存不会因文件已存在而失败(t *testing.T) {
	s := InDir(t.TempDir())
	if err := s.Save(Default()); err != nil {
		t.Fatal(err)
	}
	st := Default()
	st.TotalCreated = 3
	// Windows rename 语义的回归测试点。
	if err := s.Save(st); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Load(); got.TotalCreated != 3 {
		t.Fatalf("got %d", got.TotalCreated)
	}
}

func Test损坏的文件不阻断启动(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, FileName), []byte("{ this is not json"), 0o644)
	st, warning := InDir(dir).Load()
	if len(st.Tunnels) != 0 || warning == "" {
		t.Fatal("损坏文件必须退回空列表并给出可见告警")
	}
}

func Test不认识的版本退回默认值(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, FileName), []byte(`{"version":999,"totalCreated":5,"tunnels":[]}`), 0o644)
	st, warning := InDir(dir).Load()
	if st.TotalCreated != 0 {
		t.Fatal("不应沿用未知版本的字段")
	}
	if warning == "" {
		t.Fatal("应告警")
	}
}

func Test缺字段的旧文件仍可读(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, FileName), []byte(`{"version":1,"tunnels":[{"port":3000}]}`), 0o644)
	st, warning := InDir(dir).Load()
	if warning != "" || len(st.Tunnels) != 1 || st.Tunnels[0].Archived || st.Tunnels[0].Tags == nil {
		t.Fatalf("got %+v %q", st, warning)
	}
}

func Test落盘内容不含公网链接字段(t *testing.T) {
	dir := t.TempDir()
	s := InDir(dir)
	err := s.Save(State{
		Version: Version, TotalCreated: 1,
		Tunnels: []Tunnel{{
			Port: 3000, Label: ptr("dev"), AutoStart: true,
			// 站点信息也落盘，同样不得夹带公网链接。
			Site: &SiteInfo{Title: ptr("dev server")},
			Tags: []string{"前端"},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	// 不变量 6 的回归测试：链接不得出现在落盘文件中。
	raw, _ := os.ReadFile(filepath.Join(dir, FileName))
	if strings.Contains(string(raw), "trycloudflare") || strings.Contains(string(raw), "publicUrl") {
		t.Fatalf("落盘内容含链接：%s", raw)
	}
}

func Test无路径时降级为内存模式(t *testing.T) {
	s := New("")
	st, warning := s.Load()
	if len(st.Tunnels) != 0 || warning == "" {
		t.Fatal("降级应告知用户配置不会保存")
	}
	if err := s.Save(Default()); err != nil {
		t.Fatal("内存模式写入应静默成功")
	}
}
