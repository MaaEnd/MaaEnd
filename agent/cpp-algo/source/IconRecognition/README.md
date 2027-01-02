# IconRecognition

本模块提供物品图标识别 `IconRecognition:Item` 和角色头像识别 `IconRecognition:Character`。调用方提供当前界面的 `grid_type` 和 Maa ROI（干员识别可省略，默认全屏），组件返回 ID、属性、位置与匹配分数；界面跳转和后续操作仍由 Pipeline 或业务 Service 控制。

两个识别器各自提供 `recognize` 入口。调用参数、参考 ROI、返回字段和错误处理分别放在对应的开发者使用指南中；本目录其余文档只面向组件维护者。

运行时只读取公开资源：

- `assets/data/IconRecognition/recognition_items.json`
- `assets/data/IconRecognition/recognition_characters.json`
- `assets/resource/image/IconRecognition/char/`（竖卡、战斗和切换栏头像）
- `assets/resource/image/IconRecognition/<rarity>/*.png`（常规图标）
- `assets/resource/image/IconRecognition/Big/<rarity>/*.png`（拒识后使用的备用大图）
- `assets/locales/interface/*.json`

详细文档：

- [物品识别开发者指南：调用、参数、ROI 与返回值](../../../../docs/zh_cn/developers/components/item-recognition.md)
- [干员识别开发者指南：调用、参数、ROI 与返回值](../../../../docs/zh_cn/developers/components/character-recognition.md)
- [内部架构与维护边界](docs/architecture.md)
- [识别算法](docs/algorithm.md)
- [网格配置维护](docs/grid-profiles.md)
- [测试命令与人工审核图](docs/testing.md)
- [资源下载与发布工具](../../../../tools/icon_recognition/README.md)

截图或识别前，建议先将鼠标移动到不会遮挡物品网格的位置（例如左上角），并使用 `pre_wait_freezes`、`post_wait_freezes` 或等效机制等待画面稳定。
