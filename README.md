# BitAria Official Plugins

BitAria 官方维护的独立外置插件仓库，包含全部 L1 界面与布局插件、L2 功能插件、L3 多声源引擎插件，以及以 Git Submodule 引入的官方插件开发模板。

## 目录结构

- `providers/netease/`：网易云音乐 L3 外置桥接引擎（Go，跨平台编译为 `bitaria-ncm-bridge`）
- `providers/qqmusic/`：QQ 音乐 L3 外置沙箱脚本（JavaScript，`noarch`）
- `skins/official.layout-classic-sidebar/`：经典三段式布局（官方 L1 布局插件，`mainShell`）
- `skins/official.material-you-nowplaying/`：Material You 莫奈全面美化（官方 L1 界面插件，`nowPlaying`）
- `features/official.playback-enhancer/`：听歌效率助手（官方 L2 功能插件）
- `template/`：官方插件开发模板（Git Submodule，指向 [TnoxouL/bitaria-plugin-template](https://github.com/TnoxouL/bitaria-plugin-template)）

## 克隆与参考模板开发

```bash
git clone --recurse-submodules https://github.com/TnoxouL/bitaria-official-plugins.git
```

如已克隆本仓库但尚未拉取模板子模块，可执行：

```bash
git submodule update --init --recursive
```

## 本地打包

```bash
# 全量打包所有官方插件
./scripts/build-all.sh 0.6.2

# 仅打包单个插件（如单独发布布局插件）
./scripts/build-single.sh official.layout-classic-sidebar 0.7.0
```

## 发布规范

- **全量版本发布**：推送 `v<version>` 标签（例如 `v0.6.2`），触发全量打包发布。
- **单插件独立发布**：推送 `<plugin-id>-v<version>` 标签（例如 `official.layout-classic-sidebar-v0.7.0`），仅构建并发布该插件的独立 Release，不重复打包其他未变更插件。
