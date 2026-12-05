# ClipDav Wire Protocol & Crypto Specification

ClipDav synchronizes only the **latest text clipboard entry** across Windows, Linux, and Android through a single WebDAV JSON resource.

## 1. Target WebDAV Endpoint

- User configures `webdav_url`.
- Resolution rule:
  - Trim whitespace.
  - If `webdav_url` ends with `/` or its last path segment does not end with `.json` (case-insensitive), append `clipdav-latest.json` (inserting `/` if missing).
  - Otherwise use `webdav_url` directly.

Example:
- `https://dav.jianguoyun.com/dav/MyClip` -> `https://dav.jianguoyun.com/dav/MyClip/clipdav-latest.json`
- `https://dav.example.com/clip/custom.json` -> `https://dav.example.com/clip/custom.json`

## 2. JSON Envelope (`clipdav-latest.json`)

```json
{
  "version": 1,
  "encrypted": true,
  "type": "text",
  "device_id": "win-a1b2c3d4",
  "timestamp": 1733330000123,
  "hash": "<lowercase hex SHA-256 of UTF-8 plaintext>",
  "nonce": "<standard base64 of 12-byte random IV>",
  "content": "<standard base64 of AES-256-GCM(ciphertext || 16-byte tag)>"
}
```

### Fields
- `version` (`int`): Protocol version, currently `1`.
- `encrypted` (`bool`): `true` when `secret_key` is non-empty, `false` otherwise.
- `type` (`string`): Currently `"text"`.
- `device_id` (`string`): Stable per-installation identifier (e.g., `win-a1b2c3d4`, `linux-a1b2c3d4`, `android-a1b2c3d4`).
- `timestamp` (`int64`): Unix epoch milliseconds when the payload was created.
- `hash` (`string`): Lowercase hex SHA-256 of the **UTF-8 plaintext** bytes.
- `nonce` (`string`): Empty `""` if `encrypted == false`; standard Base64 (RFC 4648 with `=` padding) of 12-byte random IV if `encrypted == true`.
- `content` (`string`): Raw UTF-8 plaintext if `encrypted == false`; standard Base64 (RFC 4648 with `=` padding) of `AES-256-GCM(ciphertext || 16-byte tag)` if `encrypted == true`.

## 3. Cryptography

When `secret_key` is non-empty:
1. **Key Derivation (KDF)**:
   - Algorithm: `PBKDF2-HMAC-SHA256`
   - Password: `UTF8(secret_key)`
   - Salt: `UTF8("clipdav-kdf-v1")` (14 bytes)
   - Iterations: `100000`
   - Derived key length: `32` bytes (256 bits)
   - Derived key is cached per `secret_key`.
2. **Encryption**:
   - Cipher: `AES-256-GCM`
   - Nonce/IV: `12` cryptographically random bytes per message
   - AAD: empty (`0` bytes)
   - Tag: `128` bits (`16` bytes), appended immediately after ciphertext (`ciphertext || tag`).

## 4. WebDAV Transport & Caching

- Authentication: HTTP Basic Auth (`Authorization: Basic ...` using UTF-8 `username:password`).
- **Pull (`GET`)**:
  - Send `If-None-Match: <lastETag>` when `lastETag` is known.
  - `304 Not Modified`: remote has not changed; do nothing.
  - `404 Not Found`: remote file does not exist yet; treat as empty state (not an error).
  - `200 OK`: parse envelope, verify `hash`, decrypt if needed, save returned `ETag`.
- **Push (`PUT`)**:
  - Send `Content-Type: application/json; charset=utf-8`.
  - On `200`/`201`/`204`, record returned `ETag` if present.
- **Rate Limits & Errors**:
  - `429 Too Many Requests`: respect `Retry-After` header (seconds) or apply exponential backoff up to `60s`.
  - `5xx` / network errors: exponential backoff up to `60s`.

## 5. Echo-Loop Prevention & Guards

1. Empty / whitespace-only edge guard: empty strings (`""`) are not uploaded.
2. Size guard: UTF-8 plaintext exceeding `max_bytes` (default `524288` bytes / 512 KiB) is skipped.
3. Track `lastRemoteHash` and `lastLocalHash`:
   - Before writing pulled remote text to the local clipboard, set `lastRemoteHash = payload.Hash` and `lastLocalHash = payload.Hash`.
   - On local clipboard change: compute `h = SHA256Hex(text)`. Skip upload if `h == lastRemoteHash` or `h == lastLocalHash`.
   - On remote pull: skip local clipboard write if `payload.DeviceID == cfg.DeviceID` or `payload.Hash == lastLocalHash` or `payload.Hash == lastRemoteHash`.
