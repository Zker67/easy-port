# internal/secret

把敏感字符串加密后再落盘。当前只用来保存 Cloudflare API Token（`state.json` 的 `cloudflare.tokenEnc`）。

## 怎么加密

- Windows：DPAPI（`CryptProtectData`，当前用户范围，带固定附加熵）。只有同一台电脑上的同一个 Windows 用户能解开，拷走 `state.json` 也读不出明文。
- 其他系统：`Protect` / `Unprotect` 直接返回 `ErrUnsupported`，调用方据此拒绝保存，**不退化成明文**。

## 接口

| 函数 | 说明 |
|---|---|
| `Protect(plain) (string, error)` | 返回 base64 密文；空串报错 |
| `Unprotect(enc) (string, error)` | 解密；换了电脑或 Windows 用户时失败，上层提示用户重新填写 |

## 测试

`go test ./internal/secret/`：往返一致、密文不含明文、伪造密文解不开。
