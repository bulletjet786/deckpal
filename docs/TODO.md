# DeckPal（Deck 搭子）TODO

- [ ] **B 站宣传视频**
  - 录制并发布 Deck 搭子在 Steam Deck 真机上的安装、掌机原生文件管理、局域网传文件及应用内 OTA 更新演示视频。

- [ ] **「添加到 Steam」自动设置封面与艺术作品**
  - 现状：目前通过 `steamos-add-to-steam` / `steam://addnonsteamgame/` 将 Deck 搭子添加为非 Steam 游戏后，Steam 游戏库中不会自动应用封面、宽卡、详情页头图与图标。
  - 方向：复用仓库已有的全套素材（`assets/steam/` 下的 `capsule_600x900.png`、`wide_920x430.png`、`hero_1920x620.png`、`icon_512x512.png`），在添加完成后自动计算/读取 `shortcuts.vdf` 中对应的非 Steam 游戏 AppID，并将对应尺寸图片写入 `~/.local/share/Steam/userdata/<uid>/config/grid/`（`<appid>p.png`、`<appid>.png`、`<appid>_hero.png`、`<appid>_icon.png`）。
