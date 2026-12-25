#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""Generate parity test fixtures + golden values from the Python engine.

Creates test images under engine/testdata/img/ and writes
engine/testdata/golden.json with the Python engine's hashes, colour
signatures, sharpness and pairwise classification for every image.

Re-run after any change to the Python engine or the image set:
    python3 generate_golden.py
"""
import json
import os
import sys

sys.path.insert(0, os.path.join(os.path.dirname(__file__), "..", "..", ".."))
from PIL import Image, ImageDraw, ImageEnhance, ImageOps
import numpy as np

import dedup_v3 as e

HERE = os.path.dirname(os.path.abspath(__file__))
IMG = os.path.join(HERE, "img")
os.makedirs(IMG, exist_ok=True)

rng = np.random.default_rng(7)


def photo_like(w=640, h=480):
    """A photo-like image: gradient sky, sun, ground, noise, shapes."""
    arr = np.zeros((h, w, 3), dtype=np.uint8)
    for y in range(h):
        arr[y, :, 0] = int(30 + 120 * y / h)
        arr[y, :, 1] = int(60 + 90 * y / h)
        arr[y, :, 2] = int(150 - 60 * y / h)
    arr += rng.integers(0, 25, (h, w, 1), dtype=np.uint8)
    im = Image.fromarray(arr)
    d = ImageDraw.Draw(im)
    d.ellipse([w // 2 - 60, 40, w // 2 + 60, 160], fill=(255, 220, 90))
    d.rectangle([0, h - 120, w, h], fill=(40, 110, 50))
    d.rectangle([80, h - 260, 200, h - 120], fill=(150, 90, 40))
    d.polygon([(300, 200), (420, 320), (300, 320)], fill=(200, 40, 40))
    return im


def main():
    base = photo_like()
    base.save(os.path.join(IMG, "base.png"))
    base.save(os.path.join(IMG, "base_q80.jpg"), quality=80)
    base.save(os.path.join(IMG, "base.bmp"))
    base.save(os.path.join(IMG, "base.webp"), quality=90)
    base.resize((320, 240), Image.LANCZOS).save(os.path.join(IMG, "base_small.png"))
    base.rotate(90, expand=True).save(os.path.join(IMG, "base_rot90.png"))
    ImageOps.mirror(base).save(os.path.join(IMG, "base_flip.png"))
    ImageEnhance.Brightness(base).enhance(1.15).save(os.path.join(IMG, "base_bright.png"))
    w, h = base.size
    base.crop((int(w * 0.05), int(h * 0.05), int(w * 0.95), int(h * 0.95))).save(
        os.path.join(IMG, "base_crop.png"))
    # Burst: same scene shifted by 3 px (highly similar, not a duplicate).
    shifted = Image.new("RGB", base.size, (0, 0, 0))
    shifted.paste(base, (3, 2))
    shifted.save(os.path.join(IMG, "base_burst.png"))
    # Synthetic stress images.
    Image.fromarray(rng.integers(0, 256, (480, 640), dtype=np.uint8), "L").convert("RGB").save(
        os.path.join(IMG, "noise.png"))
    grad = np.tile(np.linspace(0, 255, 640, dtype=np.uint8), (480, 1))
    grad = np.clip(grad.astype(int) + rng.integers(-4, 5, (480, 640)), 0, 255).astype(np.uint8)
    gimg = Image.fromarray(grad, "L").convert("RGB")
    d = ImageDraw.Draw(gimg)
    d.rectangle([100, 100, 300, 300], fill=(30, 30, 30))
    d.ellipse([400, 200, 560, 360], fill=(220, 220, 220))
    gimg.save(os.path.join(IMG, "gradient.png"))
    blocks = np.zeros((480, 640, 3), dtype=np.uint8)
    for i, c in enumerate([(255, 0, 0), (0, 255, 0), (0, 0, 255), (255, 255, 0)]):
        blocks[:, i * 160:(i + 1) * 160] = c
    # Slight noise so the DCT low-frequency block is not degenerate:
    # perfectly flat stripes put the pHash median at ~0 and every
    # coefficient within float noise of it (numpy and pure-Python then
    # disagree with each other, so no implementation can match both).
    blocks = np.clip(blocks.astype(int) + rng.integers(-4, 5, (480, 640, 3)), 0, 255).astype(np.uint8)
    Image.fromarray(blocks).save(os.path.join(IMG, "blocks.png"))
    # EXIF pair: same pixels, different DateTimeOriginal.
    exif_a = Image.Exif()
    exif_a[0x9003] = "2025:09:10 03:04:10"
    exif_a[0x0112] = 1
    base.save(os.path.join(IMG, "exif_a.jpg"), exif=exif_a)
    exif_b = Image.Exif()
    exif_b[0x9003] = "2025:09:10 03:04:15"
    exif_b[0x0112] = 1
    base.save(os.path.join(IMG, "exif_b.jpg"), exif=exif_b)
    # EXIF orientation: same pixels stored rotated 90 CW (tag 6).
    exif_o = Image.Exif()
    exif_o[0x0112] = 6
    base.rotate(-90, expand=True).save(os.path.join(IMG, "exif_rot.jpg"), exif=exif_o)

    names = sorted(os.listdir(IMG))
    # Two real screenshots from the user's media library, for real-world
    # parity (PNG decode + resize on real pixels).
    real = [
        __import__("os").environ.get("PV_GOLDEN_REAL_A",""),
        __import__("os").environ.get("PV_GOLDEN_REAL_A",""),
    ]
    real_small = Image.open(real[0]).convert("RGB")
    real_small.resize((real_small.width // 2, real_small.height // 2), Image.LANCZOS).save(
        os.path.join(IMG, "real_small.png"))
    names.append("real_small.png")

    photos = {}
    golden = {"images": {}, "pairs": []}
    for name in names:
        path = os.path.join(IMG, name)
        ph = e.Photo(path)
        photos[name] = ph
        variants = []
        for (p, d, a, c, s) in ph.variants:
            variants.append({"ph": p, "dh": d, "ah": a, "color": c})
        # small64 of the base variant, as uint8 gray values.
        small = [int(round(v * 255)) for v in ph.variants[0][4]]
        golden["images"][name] = {
            "path": path,
            "md5": ph.md5,
            "size": ph.size,
            "width": ph.width,
            "height": ph.height,
            "date": ph.date,
            "sharp": ph.sharp,
            "variants": variants,
            "small64": small,
        }
        print(f"{name}: {ph.width}x{ph.height} sharp={ph.sharp:.2f} date={ph.date!r}")
    for name in ("image.png", "image-f5a12efe.png"):
        path = [r for r in real if r.endswith(name)][0]
        ph = e.Photo(path)
        photos[name] = ph
        variants = []
        for (p, d, a, c, s) in ph.variants:
            variants.append({"ph": p, "dh": d, "ah": a, "color": c})
        small = [int(round(v * 255)) for v in ph.variants[0][4]]
        golden["images"][name] = {
            "path": path,
            "md5": ph.md5,
            "size": ph.size,
            "width": ph.width,
            "height": ph.height,
            "date": ph.date,
            "sharp": ph.sharp,
            "variants": variants,
            "small64": small,
        }
        print(f"{name}: {ph.width}x{ph.height} sharp={ph.sharp:.2f} date={ph.date!r}")

    pairs = [
        ("base.png", "base_q80.jpg"),
        ("base.png", "base_small.png"),
        ("base.png", "base_rot90.png"),
        ("base.png", "base_flip.png"),
        ("base.png", "base_bright.png"),
        ("base.png", "base_crop.png"),
        ("base.png", "base_burst.png"),
        ("base.png", "noise.png"),
        ("base.png", "gradient.png"),
        ("base.png", "blocks.png"),
        ("exif_a.jpg", "exif_b.jpg"),
        ("base.png", "exif_a.jpg"),
        ("base.png", "exif_rot.jpg"),
        ("base_q80.jpg", "base_small.png"),
        ("image.png", "real_small.png"),
        ("image.png", "image-f5a12efe.png"),
    ]
    for a, b in pairs:
        pa, pb = photos[a], photos[b]
        p, d, ah, color, pix = e.best_distances(pa, pb)
        tier, reason, sim = e.classify(pa, pb)
        golden["pairs"].append({
            "a": a, "b": b, "tier": tier, "reason": reason, "sim": sim,
            "p": p, "d": d, "ah": ah, "color": color, "pix": pix,
        })
        print(f"{a} vs {b}: {tier} sim={sim} p={p} d={d} ah={ah} color={color:.4f} pix={pix:.4f}")

    with open(os.path.join(HERE, "golden.json"), "w", encoding="utf-8") as f:
        json.dump(golden, f)
    print("wrote golden.json")


if __name__ == "__main__":
    main()
