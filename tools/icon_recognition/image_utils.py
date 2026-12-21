"""识别资源发布时共用的图片比较。"""

from pathlib import Path

from PIL import Image


def same_image_pixels(source: Path, destination: Path) -> bool:
    # CI 会无损优化已发布的 PNG，编码不同不代表上游换图。
    if not destination.is_file():
        return False
    if source.read_bytes() == destination.read_bytes():
        return True
    try:
        with Image.open(source) as source_image, Image.open(destination) as existing:
            return (
                source_image.size == existing.size
                and source_image.convert("RGBA").tobytes() == existing.convert("RGBA").tobytes()
            )
    except OSError:
        return False
