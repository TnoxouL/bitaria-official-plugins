# BitAria Official Plugins

BitAria 官方维护的独立外置插件仓库，包含全部 L1 界面皮肤包、L2 功能插件包与 L3 多声源引擎包。

## 目录结构

- `providers/netease/`：网易云音乐 L3 外置桥接引擎（Go，跨平台编译为 `bitaria-ncm-bridge`）
- `providers/qqmusic/`：QQ 音乐 L3 外置沙箱脚本（JavaScript，`noarch`）
- `skins/`：官方 L1 声明式配色皮肤包（`official.abyss-aurora`、`official.kyoto-crimson`、`official.editorial-cream`）
- `features/`：官方 L2 功能插件包（`official.playback-enhancer` 听歌效率助手）

## 本地打包

```bash
./scripts/build-all.sh 0.6.1
```

产物统一输出至 `dist/release/`，包含所有平台的 `.zip` 插件包与 `SHA256SUMS.txt`。
