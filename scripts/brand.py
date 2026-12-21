"""Rasterize the original vector mark and trace refracted light along the sign-in bridge.
Development only. Requires NumPy, Pillow, CairoSVG and libcairo.
"""
from pathlib import Path
from io import BytesIO
import random
from xml.etree import ElementTree
import cairosvg
import numpy as np
from PIL import Image, ImageFilter

assets = Path(__file__).resolve().parents[1] / "assets"
svg = (assets / "bifrost.svg").read_text()


def mark(size, palette=None):
    root = ElementTree.fromstring(svg)
    for path in root:
        if palette:
            path.set("fill", palette[path.get("id")])
    png = cairosvg.svg2png(bytestring=ElementTree.tostring(root), output_width=size, output_height=size)
    return Image.open(BytesIO(png))


def light(dark):
    rng = random.Random(37)
    h = 240
    y, x = np.mgrid[:h*2, :800] / 2
    dx, dy = x - 200, y - 99
    t = np.maximum(0, dy / 128)
    spread = 6 + 252*t**2
    offset = dx
    # A soft envelope keeps the artwork clear of controls and caption chrome.
    fade = np.clip((h-y)/30, 0, 1)*np.clip(y/18, 0, 1)
    fade *= np.clip((dy+4)/14, 0, 1)
    fade *= np.clip((t-.98)*-4,0,1)
    rgb = np.zeros((*x.shape,3))
    # Amber filaments, with an ivory core and copper falloff.
    colors = np.array([[.42,.55,.8],[.82,.87,1],[1,.82,.47],[1,.93,.77],
                       [1,.8,.4],[1,.57,.15],[1,.41,.08]]) if dark else np.array(
                      [[.51,.34,.16],[.48,.35,.19],[.15,.22,.44],[.13,.54,.81],
                       [.05,.34,.67],[.15,.48,.82],[.22,.60,.88]])
    def add(mask,color):
        for i,c in enumerate(color):
            rgb[:,:,i] += mask*c
    for i in range(88):
        lane = rng.uniform(-1,1)
        pos = (lane+1)*2.99
        color = colors[int(pos)]*(1-pos%1)+colors[int(pos)+1]*(pos%1)
        dist = offset-lane*spread
        w = (.12 + rng.random()**4*1.9) * (.45+t)
        intensity = (.12+rng.random()**3*.94)*(.42+.58*np.cos(t*6+rng.random()*8)**2)
        add(intensity * (np.exp(-.5*(dist/w)**2)+.065*np.exp(-.5*(dist/(4+6*w))**2)),color)
    rgb *= fade[:,:,None]
    r = np.hypot(dx,dy)
    star = np.exp(-r/18)
    flare = (np.exp(-np.abs(dx)/23-np.abs(dy)*2.1)+np.exp(-np.abs(dy)/15-np.abs(dx)*2.4))
    add(star*1.7 + flare*3.5 + 4*np.exp(-r*r/34), [1,.65,.39] if dark else [.13,.54,.96])
    add(np.exp(-((dx/80)**2+(dy/35)**2))*.25,[.68,.4,.16] if dark else [.05,.22,.57])
    for i in range(420):
        j,k=rng.randrange(h*2),rng.randrange(800)
        rgb[j,k]+=rng.random()**3*.75
    rgb *= 1+np.random.default_rng(42).normal(0,.055,(*x.shape,1))
    rgb *= (np.clip(y/10,0,1)*np.clip((h-y)/15,0,1))[:,:,None]
    base=np.array([16,17,20] if dark else [249,250,251])
    result = base + ((255-base) if dark else -base)*(1-np.exp(-rgb*(1 if dark else .56)))
    if not dark:
        # Keep a luminous core on mist white instead of inverting it with the rays.
        core = np.clip(np.exp(-r*r/110) + .75*flare, 0, 1)[..., None]
        result = result*(1-core) + np.array([255,255,249])*core
    return Image.fromarray(np.uint8(np.clip(np.rint(result),0,255)))


def corona():
    """Study 01. Compose the entire tile once at the Dock's inner resolution."""
    size = 824
    y, x = np.mgrid[:size, :size].astype(np.float32) / (size - 1)

    def mask(part):
        shape = mark(1872, {part: "white", "bridge" if part == "star" else "star": "none"})
        layer = Image.new("L", (size, size))
        # The asymmetric vector needs a 24px optical correction to center the star.
        layer.paste(shape.getchannel("A").resize((624, 624), Image.Resampling.LANCZOS), (76, 116))
        return np.asarray(layer) / 255

    def glow(rx, ry):
        return np.exp(-((x-.5)/rx)**2 - ((y-.337)/ry)**2)

    def color(hex_value):
        return np.array(list(bytes.fromhex(hex_value))) / 255

    def blend(a, b, weight):
        return a + (b-a)*weight[..., None]

    star, bridge = mask("star"), mask("bridge")
    silhouette = Image.fromarray(np.uint8(np.maximum(star, bridge)*255))
    def bloom(radius):
        return np.asarray(silhouette.filter(ImageFilter.GaussianBlur(radius*size/512))) / 255

    sky = blend(color("0c0a0b"), color("ae5822"), .7*glow(.37,.32))
    stops = [color(c) for c in ("fffcec","ffeba9","e5944f","a64b29")]
    gold = np.stack([np.interp(y*1.75-.6, np.linspace(0,1,4), ch) for ch in zip(*stops)], -1)
    tile = blend(sky, gold, bridge)
    tile += .43*(bloom(20)+.4*bloom(8))[..., None]*color("ffdcb5")
    tile = blend(tile, color("fffefa"), star)
    rays = .65*glow(.24,.002) + .75*glow(.002,.21) + .4*glow(.05,.05)
    tile += rays[..., None]*color("ffdcab")
    edge = 1 - ((np.abs(x-.5)*2)**4.4 + (np.abs(y-.5)*2)**4.4)**(1/4.4)
    grain = np.random.default_rng(11).standard_normal(x.shape)
    tile += (.018*grain + .1*(np.exp(-abs(edge-.008)*130)*(.9-y)+.16-y*.32))[..., None]
    image = Image.fromarray(np.uint8(np.clip(tile*255+.5, 0, 255)))
    image.putalpha(Image.fromarray(np.uint8(np.clip(edge*size/2+.5, 0, 1)*255)))
    image.save(assets/"bifrost.png")
    mask = Image.new("RGBA", (144,144), "white")
    mask.putalpha(silhouette.resize(mask.size, Image.Resampling.LANCZOS))
    mask.save(assets/"bifrost-mask.png")


if __name__ == "__main__":
    corona()
    mark(144, {"star": "white", "bridge": "white"}).save(assets/"bifrost-template.png")
    for dark,mode in [(True,"dark"),(False,"light")]:
        light(dark).save(assets/f"portal-{mode}.png")
