package main

import (
	"bangod/core"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

type blob struct {
	Size uint32
	Data *byte
}

var crypt = syscall.NewLazyDLL("crypt32.dll")

func cryptBytes(in []byte, decrypt bool) ([]byte, error) {
	if len(in) == 0 || len(in) > 16384 {
		return nil, fmt.Errorf("密钥数据长度无效")
	}
	b := blob{uint32(len(in)), &in[0]}
	var out blob
	var r uintptr
	var e error
	if decrypt {
		r, _, e = crypt.NewProc("CryptUnprotectData").Call(uintptr(unsafe.Pointer(&b)), 0, 0, 0, 0, 1, uintptr(unsafe.Pointer(&out)))
	} else {
		r, _, e = crypt.NewProc("CryptProtectData").Call(uintptr(unsafe.Pointer(&b)), p("BanGod Quant API"), 0, 0, 0, 1, uintptr(unsafe.Pointer(&out)))
	}
	if r == 0 {
		return nil, fmt.Errorf("Windows DPAPI 操作失败: %v", e)
	}
	defer call(k, "LocalFree", uintptr(unsafe.Pointer(out.Data)))
	if out.Size == 0 || out.Size > 16384 || out.Data == nil {
		return nil, fmt.Errorf("DPAPI 输出异常")
	}
	return append([]byte(nil), unsafe.Slice(out.Data, int(out.Size))...), nil
}
func credPath() string { return filepath.Join(filepath.Dir(path), "okx_account.dpapi") }
func validCred(c core.Credentials) bool {
	for _, s := range []string{c.Key, c.Secret, c.Passphrase} {
		if len(s) == 0 || len(s) > 256 {
			return false
		}
		for _, r := range s {
			if r < 32 {
				return false
			}
		}
	}
	return true
}
func storeCred(c core.Credentials) error {
	if !validCred(c) {
		return fmt.Errorf("请完整填写三个 API 字段")
	}
	b, e := json.Marshal(c)
	if e != nil {
		return e
	}
	defer clear(b)
	enc, e := cryptBytes(b, false)
	if e != nil {
		return e
	}
	return atomicLocal(credPath(), enc)
}
func loadCred() (core.Credentials, error) {
	var c core.Credentials
	b, e := os.ReadFile(credPath())
	if e != nil {
		return c, e
	}
	d, e := cryptBytes(b, true)
	if e != nil {
		return c, e
	}
	defer clear(d)
	e = json.Unmarshal(d, &c)
	if e == nil && !validCred(c) {
		e = fmt.Errorf("已存配置无效")
	}
	return c, e
}
func atomicLocal(name string, b []byte) error {
	if e := os.MkdirAll(filepath.Dir(name), 0700); e != nil {
		return e
	}
	f, e := os.CreateTemp(filepath.Dir(name), "config-*.tmp")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	if _, e = f.Write(b); e != nil {
		f.Close()
		return e
	}
	if e = f.Sync(); e != nil {
		f.Close()
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	return os.Rename(f.Name(), name)
}
func readAPICred() core.Credentials {
	return core.Credentials{Key: apiGet(202), Secret: apiGet(204), Passphrase: apiGet(206), Demo: call(u, "SendMessageW", apiControls[207], 0xf0, 0, 0) == 1}
}
