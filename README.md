# YoMuse

面向 NAS 的轻量一体化影视自动化与网盘 STRM / 302 播放中枢。

- **单静态二进制容器**：纯 Go + SQLite（零 CGO），前端静态产物内嵌托管，Alpine 镜像体积约 60 MB，常驻内存约 100 MiB。
- **Rust WASM 识别 / 过滤 / RSS 内核**：通过 `wazero` 并发实例池运行 `MoviePilot-Rust`（`wasm32-wasip1`），支持规则/自定义识别词缓存与 OpenAI 兼容 LLM 兜底识别。
- **多网盘 STRM 与 302 播放**：仓内内置 `pkg/cloud`、`pkg/strm`、`pkg/playback`，覆盖 115 / 移动云盘 / 夸克 / 阿里云盘，支持全量/指定目录/增量/试生成 STRM、缺失修复、入口迁移、签名 302 播放与 Emby 延迟回收站联动删除（绝不永久删除云端文件）。
- **4 条无人值守自动化闭环**：qB 完工自动整理 + Emby 局部刷新、RSS 自动匹配推送 + 新建订阅首搜、Emby 删除 Webhook + 延迟回收站与本地联动删除、订阅助手增强（洗版单集转全季、删种补搜、卡死重搜、长休眠）。
- **Swiss Columns VI v1.0 界面**：暗房黑（默认）/ 瑞士白双主题，本地打包 `Inter` 与 `JetBrains Mono` 字体（零外部 CDN），3 组 9 项极简导航与统一仪表盘 / STRM 工作台。

## Docker Compose 快速部署

参考 [`docker-compose.example.yml`](./docker-compose.example.yml)：

```yaml
services:
  yomuse:
    image: ghcr.io/yyhoworks/yomuse:latest
    container_name: yomuse
    restart: unless-stopped
    ports:
      - "8798:8798"
    environment:
      - TZ=Asia/Shanghai
      - YOMUSE_ADDR=:8798
      - YOMUSE_DATA_DIR=/data
      - YOMUSE_BASE_URL=http://192.168.1.10:8798
    volumes:
      - ./data:/data
      - ./strm:/strm
      - /path/to/downloads:/downloads
      - /path/to/media:/media
```

首次启动若未设置 `YOMUSE_ADMIN_PASSWORD`，程序会自动生成随机管理员密码并输出到容器日志（默认用户名 `admin`），登录后请在「设定」中修改。

## 从源码构建

> 克隆时请附带 `--recursive` 拉取 `third_party/MoviePilot-Rust` 子模块。

1. **编译 Rust WASM 内核**（需安装 `wasm32-wasip1` 目标）：
   ```bash
   rustup target add wasm32-wasip1
   cargo build --manifest-path rust/mp-core-wasm/Cargo.toml --release --target wasm32-wasip1
   mkdir -p dist
   cp rust/mp-core-wasm/target/wasm32-wasip1/release/mp_core_wasm.wasm dist/mp_core_wasm.wasm
   ```
   Windows PowerShell 可直接运行：
   ```powershell
   powershell -ExecutionPolicy Bypass -File scripts/build-wasm.ps1
   ```
2. **构建前端**：
   ```bash
   cd web && npm ci && npm run build && cd ..
   ```
3. **测试与编译 Go 后端**：
   ```bash
   go vet ./...
   go test -v ./... -count=1
   go build -o dist/yomuse ./cmd/yomuse
   ```

## 许可与致谢

本项目采用 [GNU AGPL-3.0](./LICENSE) 许可协议开源。

- 识别、过滤与 RSS 解析内核以子模块方式引用 [MoviePilot-Rust](https://github.com/jxxghp/MoviePilot-Rust)（GPL-3.0-or-later）。
- 前端底座精简改编自 [MoviePilot-Frontend](https://github.com/jxxghp/MoviePilot-Frontend)（MIT License），保留原作者版权声明与致谢。
- 多网盘、STRM 与 302 播放内核（`pkg/cloud`、`pkg/strm`、`pkg/playback`）源自 `YoLink`（AGPL-3.0）。
- 中文字体分片包 `harmonyos-sans-sc-webfont-splitted` 封装自华为 HarmonyOS Sans 字体，字体本体遵循 [HarmonyOS Sans Fonts License Agreement](https://developer.huawei.com/consumer/cn/doc/design-guides/font-0000001828772001)。
