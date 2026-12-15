# YoMovie

面向 NAS 的轻量一体化影视自动化与网盘 STRM 中枢。

- **后端**：Go + SQLite（纯 Go 零 CGO，单静态二进制）
- **识别 / 过滤 / RSS 内核**：通过 `wazero` 嵌入 `MoviePilot-Rust`（`wasm32-wasip1`）
- **网盘 / STRM / 302 播放 / Emby 联动删除**：复用 `YoLink` 共享 Go 内核（115 / 移动云盘 / 夸克 / 阿里云盘）
- **PT 聚合索引**：对接开源 Prowlarr（Torznab）+ 原生直连 RSS
- **前端**：Vite + Vue 3 + TypeScript（`go:embed` 单文件打包，对齐 MoviePilot 导航习惯与液态玻璃皮肤）

## 本地构建

1. 编译 Rust WASM 内核（需安装 `wasm32-wasip1` 目标）：
   ```powershell
   powershell -ExecutionPolicy Bypass -File scripts/build-wasm.ps1
   ```
2. 运行 Go 测试与校验：
   ```powershell
   go vet ./...
   go test ./...
   ```

## 许可与致谢

本项目按 GNU AGPL-3.0 许可协议分发。识别、过滤与 RSS 内核以子模块方式引用 [MoviePilot-Rust](https://github.com/jxxghp/MoviePilot-Rust)（GPL-3.0-or-later），多网盘与 STRM/302 能力复用 [YoLink](https://github.com/yyhoworks/YoLink)（AGPL-3.0）。
