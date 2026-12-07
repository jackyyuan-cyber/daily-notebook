# 同步核心的测试

iOS 同步代码在 `ios/DailyNotebook/Sync/`。这个 SwiftPM 包把其中不依赖界面的文件（连同 `Data/` 里的 SQLite、Schema、Dates）用符号链接接进来，在 Mac 上直接跑测试，不需要模拟器。编译设置和应用一致（默认 MainActor 隔离、Swift 6）。

```bash
cd ios/SyncTests && swift test
```

不带任何环境变量时，跑的是：引擎用例（对照 `internal/syncer/engine_test.go`）、线格式、加解密、连接流程，以及用仓库里的固定样本做的跨端对照。下面三组变量各打开一部分额外检查。

## 和 Mac 端代码互相对照

`Tests/SyncCoreTests/Fixtures/` 里的两个样本是 Mac 端的真实代码生成的：

- `mac-objects.json`：Mac 端同步引擎（`internal/syncer`）上传的 75 个对象。iOS 拉下来再传上去，必须逐字节相同。
- `go-fixture.json`：Go 端生成的 `sync.json`、密钥、密封的记录和文件流、COS 签名。

Mac 端格式有变动时重新生成（在仓库根目录执行）：

```bash
mkdir -p /tmp/dn-interop/go /tmp/dn-interop/swift
go run ./ios/SyncTests/Tools/macdevice write ios/SyncTests/Tests/SyncCoreTests/Fixtures/mac-objects.json
cp ios/SyncTests/Tools/mac_interop_test.go.txt zz_ios_interop_test.go
DN_IOS_OUT=/tmp/dn-interop/go go test -run TestIOSInteropWrite -count=1 .
cp /tmp/dn-interop/go/fixture.json ios/SyncTests/Tests/SyncCoreTests/Fixtures/go-fixture.json
```

反方向，让 Mac 端的代码读 iOS 写出的东西：

```bash
cd ios/SyncTests && DN_IOS_INTEROP_IN=/tmp/dn-interop/go DN_IOS_INTEROP_OUT=/tmp/dn-interop/swift swift test
cd ../.. && DN_IOS_IN=/tmp/dn-interop/swift go test -run TestIOSInteropVerify -count=1 .
go run ./ios/SyncTests/Tools/macdevice verify /tmp/dn-interop/swift/objects.json
rm zz_ios_interop_test.go
```

- `DN_IOS_INTEROP_IN`：Go 端输出目录，里面的 `stream-big.bin`（超过 2 MB 的密封文件）太大没有进仓库。
- `DN_IOS_INTEROP_OUT`：iOS 把自己写的 `sync.json`、密封记录、密封文件和各表的行放到这里。

Go 的对照测试要用主包里未导出的函数，所以以 `.txt` 存放，用的时候拷到仓库根目录，用完删掉。

## COS 的 HTTP 层

`Tools/fakecos` 是一个本地的假 COS：用官方 SDK 的签名代码校验每个请求，按 COS 的 XML 应答，列表每 3 个对象分一页。`-selftest` 会先用官方 SDK 的客户端把它自己跑一遍。

```bash
cd ios/SyncTests/Tools/fakecos && go run . -selftest
```

```bash
cd ios/SyncTests && DN_FAKE_COS=http://127.0.0.1:8377 swift test
```

它只证明请求的形状和签名与官方 SDK 一致，不能代替真实的桶。

## 在模拟器里不用账号试同步

Debug 构建是另一个应用（`app.dailynotebook.ios.dev`），数据和钥匙串与正式版分开。模拟器里的示例数据只能同步到路径前缀带 `dev` 或 `test` 的位置。

Debug 的模拟器构建里，设了 `DN_FAKE_COS_DIR` 就把这个文件夹当成桶（`DirectoryBackend`），表单里的桶名和密钥随便填：

```bash
SIMCTL_CHILD_DN_FAKE_COS_DIR=/tmp/dn-bucket xcrun simctl launch booted app.dailynotebook.ios.dev
```

`Tools/macdevice` 用 Mac 端的数据层和同步引擎对同一个文件夹同步，充当另一台设备（只支持未加密的位置；在仓库根目录执行）：

```bash
go run ./ios/SyncTests/Tools/macdevice device /tmp/dn-bucket daily-notebook-dev /tmp/dn-mac.db sync
```

其余命令：`todo <标题>`、`trash <标题>`、`note <标题> <正文>`、`spend <分> <备注>`、`list`。

加密的位置用 Go 端验证（同样需要先把 `mac_interop_test.go.txt` 拷到根目录）：

```bash
DN_IOS_LOCATION=/tmp/dn-bucket/<前缀> DN_IOS_LOCATION_PASS=<密码> go test -run TestIOSAppLocation -count=1 -v .
```
