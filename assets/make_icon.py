# Generates an original app icon (purple→blue rounded square, white play
# triangle with "broadcast" arcs) as a multi-size .ico (BMP for small sizes,
# PNG for 256) and a preview PNG.
import sys
from PIL import Image, ImageDraw

def render(size):
    S = 1024
    img = Image.new("RGBA", (S, S), (0, 0, 0, 0))
    # vertical gradient purple -> blue
    grad = Image.new("RGBA", (S, S))
    gd = ImageDraw.Draw(grad)
    top, bot = (123, 91, 245), (31, 111, 235)
    for y in range(S):
        t = y / (S - 1)
        gd.line([(0, y), (S, y)], fill=tuple(int(top[i] + (bot[i] - top[i]) * t) for i in range(3)) + (255,))
    mask = Image.new("L", (S, S), 0)
    ImageDraw.Draw(mask).rounded_rectangle([40, 40, S - 40, S - 40], radius=230, fill=255)
    img.paste(grad, (0, 0), mask)
    d = ImageDraw.Draw(img)
    # play triangle (slightly left of centre)
    cx, cy = 450, 512
    d.polygon([(cx - 150, cy - 230), (cx - 150, cy + 230), (cx + 230, cy)], fill=(255, 255, 255, 255))
    # broadcast arcs on the right
    for r, w in ((300, 56), (420, 56)):
        d.arc([cx + 40 - r, cy - r, cx + 40 + r, cy + r], start=-40, end=40, fill=(255, 255, 255, 235), width=w)
    return img.resize((size, size), Image.LANCZOS)

out = sys.argv[1]
sizes = [16, 20, 24, 32, 40, 48, 64, 256]
big = render(256)
big.save(out, format="ICO", sizes=[(s, s) for s in sizes], bitmap_format="bmp",
         append_images=[render(s) for s in sizes])
render(256).save(out.replace(".ico", ".png"))
print("ok")
