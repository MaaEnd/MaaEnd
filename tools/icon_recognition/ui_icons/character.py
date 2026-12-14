"""从已发布的角色识别表和切换栏头像生成 UI 图标。"""

import re
from pathlib import Path

from PIL import Image, ImageOps

from .generate import QUALITY_BAR_HEIGHT, RARITY_COLORS, TARGET_SIZE, _contain, _load_json

# 切换栏头像四周有半透明渐变，按原图像素统一裁边，避免按透明度裁剪导致角色缩放不一致。
PORTRAIT_CROP_PX = 8


def compose_character_icon(portrait: Image.Image, rarity: int) -> Image.Image:
    canvas = Image.new("RGBA", (TARGET_SIZE, TARGET_SIZE))
    if min(portrait.size) > 2 * PORTRAIT_CROP_PX:
        portrait = ImageOps.crop(portrait, border=PORTRAIT_CROP_PX)
    face = _contain(portrait.convert("RGBA"), canvas.size)
    # 先按整张画布居中。垂直方向多出的奇数像素留在顶部，避免底部渐隐处再多一行空隙。
    canvas.alpha_composite(face, ((TARGET_SIZE - face.width) // 2, (TARGET_SIZE - face.height + 1) // 2))
    # 色条直接覆盖底部两行，不预留高度，也不套用物品的圆角遮罩。
    canvas.paste(RARITY_COLORS[rarity], (0, TARGET_SIZE - QUALITY_BAR_HEIGHT, TARGET_SIZE, TARGET_SIZE))
    return canvas


def generate_character_icons(assets: Path) -> None:
    catalog = _load_json(assets / "data/IconRecognition/recognition_characters.json")
    portraits = assets / "resource/image/IconRecognition/char/charroundicon"
    output = assets / "resource/image/UI/Character"
    output.mkdir(parents=True, exist_ok=True)
    generated = missing = 0
    for char_id, record in catalog.items():
        if not re.fullmatch(r"chr_[a-z0-9_]+", char_id):
            raise ValueError(f"角色 ID 不能用于文件名: {char_id}")
        source = portraits / f"icon_round_{char_id}.png"
        if not source.is_file():
            print(f"警告：缺少切换栏头像，跳过 {char_id}")
            missing += 1
            continue
        with Image.open(source) as portrait:
            icon = compose_character_icon(portrait, record["rarity"])
        target = output / f"{char_id}.png"
        if target.is_file():
            with Image.open(target) as existing:
                if existing.size == icon.size and existing.convert("RGBA").tobytes() == icon.tobytes():
                    continue
        icon.save(target)
        generated += 1
    print(f"角色 UI 图标：生成 {generated}，未变化 {len(catalog) - generated - missing}，缺图 {missing}")


if __name__ == "__main__":
    generate_character_icons(Path(__file__).resolve().parents[3] / "assets")
