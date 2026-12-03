package main

import (
	"crypto/sha256"
	"embed"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

//go:embed payload/BanGodQuant.exe
var payload embed.FS
var u = syscall.NewLazyDLL("user32.dll")
var k = syscall.NewLazyDLL("kernel32.dll")

func ptr(s string) uintptr { return uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr(s))) }
func msg(s string, style uintptr) uintptr {
	r, _, _ := u.NewProc("MessageBoxW").Call(0, ptr(s), ptr("BanGod Quant 2.1 验证版 安装程序"), style)
	return r
}
func command(name string, args ...string) error {
	c := exec.Command(name, args...)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	b, e := c.CombinedOutput()
	if e != nil {
		return fmt.Errorf("%s: %w %s", name, e, string(b))
	}
	return nil
}
func psquote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
func atomic(path string, data []byte) error {
	f, e := os.CreateTemp(filepath.Dir(path), "install-*.tmp")
	if e != nil {
		return e
	}
	n := f.Name()
	defer os.Remove(n)
	if _, e = f.Write(data); e != nil {
		f.Close()
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	return os.Rename(n, path)
}

const reg = `HKCU\Software\Microsoft\Windows\CurrentVersion\Uninstall\BanGodQuantNative`

func main() {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		msg("无法取得 LOCALAPPDATA，安装终止。", 0x10)
		return
	}
	dir := filepath.Join(base, "Programs", "BanGodQuant")
	app := filepath.Join(dir, "BanGodQuant.exe")
	un := filepath.Join(dir, "Uninstall.exe")
	mutex, _, e := k.NewProc("CreateMutexW").Call(0, 0, ptr("Local\\BanGodQuantNativeV11"))
	if mutex == 0 || e == syscall.Errno(183) {
		msg("请先关闭正在运行的 BanGod Quant，再安装或卸载。", 0x30)
		return
	}
	defer func() {
		if mutex != 0 {
			k.NewProc("CloseHandle").Call(mutex)
		}
	}()
	if len(os.Args) > 1 && os.Args[1] == "/uninstall" {
		if msg("卸载 BanGod Quant？模拟账户数据将保留。", 0x24) != 6 {
			return
		}
		if e := os.Remove(app); e != nil && !os.IsNotExist(e) {
			msg("卸载失败："+e.Error(), 0x10)
			return
		}
		sc := `$d=[Environment]::GetFolderPath('Desktop'); $s=[Environment]::GetFolderPath('Programs'); Remove-Item -LiteralPath (Join-Path $d 'BanGod Quant.lnk'),(Join-Path $s 'BanGod Quant.lnk') -Force -ErrorAction SilentlyContinue`
		_ = command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", sc)
		_ = command("reg.exe", "delete", reg, "/f")
		msg("主程序已卸载，模拟数据保留。卸载器文件可能保留在安装目录。", 0x40)
		return
	}
	if msg("安装 BanGod Quant 2.1 验证版 Windows x64 独立版？\r\n\r\n无需 Python，无需下载依赖。\r\n支持现货及合约本地仿真、API 加密保存、受限单仓实盘接入。真实订单未实机联调；默认不启动。\r\n安装到："+dir+"\r\n\r\n覆盖安装不会清除模拟数据。", 0x24) != 6 {
		return
	}
	if e := os.MkdirAll(dir, 0700); e != nil {
		msg(e.Error(), 0x10)
		return
	}
	data, e := payload.ReadFile("payload/BanGodQuant.exe")
	if e != nil {
		msg(e.Error(), 0x10)
		return
	}
	if e = atomic(app, data); e != nil {
		msg("安装失败："+e.Error(), 0x10)
		return
	}
	check, e := os.ReadFile(app)
	if e != nil || sha256.Sum256(check) != sha256.Sum256(data) {
		msg("安装文件校验失败。", 0x10)
		return
	}
	self, e := os.Executable()
	if e == nil {
		var b []byte
		b, e = os.ReadFile(self)
		if e == nil {
			e = atomic(un, b)
		}
	}
	warnings := []string{}
	if e != nil {
		warnings = append(warnings, "卸载器创建失败")
	}
	sc := `$ErrorActionPreference='Stop'; $w=New-Object -ComObject WScript.Shell; foreach($f in @([Environment]::GetFolderPath('Desktop'),[Environment]::GetFolderPath('Programs'))) { $l=$w.CreateShortcut((Join-Path $f 'BanGod Quant.lnk')); $l.TargetPath=` + psquote(app) + `; $l.WorkingDirectory=` + psquote(dir) + `; $l.IconLocation=` + psquote(app+",0") + `; $l.Save() }`
	if e = command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", sc); e != nil {
		warnings = append(warnings, "快捷方式创建失败，可从安装目录启动")
	}
	if _, e = os.Stat(un); e == nil {
		for _, v := range [][2]string{{"DisplayName", "BanGod Quant 2.1 验证版"}, {"DisplayVersion", "2.1-pilot"}, {"InstallLocation", dir}, {"DisplayIcon", app + ",0"}, {"UninstallString", `"` + un + `" /uninstall`}} {
			if e = command("reg.exe", "add", reg, "/v", v[0], "/t", "REG_SZ", "/d", v[1], "/f"); e != nil {
				warnings = append(warnings, "卸载注册失败")
				break
			}
		}
	}
	s := "安装成功。\r\n" + app
	if len(warnings) > 0 {
		s += "\r\n" + strings.Join(warnings, "\r\n")
	}
	s += "\r\n\r\n立即启动？"
	if msg(s, 0x24) == 6 {
		k.NewProc("CloseHandle").Call(mutex)
		mutex = 0
		if e = exec.Command(app).Start(); e != nil {
			msg("启动失败："+e.Error(), 0x10)
		}
	}
}
