# draws the PLAYMAK icon and writes a Windows COFF resource object (.syso) with RT_ICON/RT_GROUP_ICON
import io, struct, sys
from PIL import Image, ImageDraw, ImageFilter

def draw(S=1024):
    im = Image.new("RGBA", (S, S), (0, 0, 0, 0)); d = ImageDraw.Draw(im)
    r = S * 0.2
    d.rounded_rectangle((S*.03, S*.03, S*.97, S*.97), r, fill=(150, 150, 156))
    d.rounded_rectangle((S*.06, S*.06, S*.94, S*.94), r*.85, fill=(24, 24, 26))
    # cassette body
    d.rounded_rectangle((S*.14, S*.24, S*.86, S*.76), S*.05, fill=(52, 52, 56))
    d.rounded_rectangle((S*.19, S*.29, S*.81, S*.50), S*.03, fill=(236, 226, 201))
    for i, col in enumerate([(232, 69, 44), (242, 154, 46), (242, 211, 58)]):
        d.rectangle((S*.19, S*.40 + i*S*.033, S*.81, S*.40 + (i+1)*S*.033), fill=col)
    # window + reels
    d.rounded_rectangle((S*.30, S*.53, S*.70, S*.68), S*.04, fill=(8, 8, 10))
    for cx in (S*.39, S*.61):
        d.ellipse((cx-S*.075, S*.605-S*.075, cx+S*.075, S*.605+S*.075), fill=(106, 69, 39))
        d.ellipse((cx-S*.045, S*.605-S*.045, cx+S*.045, S*.605+S*.045), fill=(236, 236, 236))
        d.ellipse((cx-S*.02, S*.605-S*.02, cx+S*.02, S*.605+S*.02), fill=(30, 30, 33))
    # glowing VFD bar on top
    glow = Image.new("RGBA", (S, S), (0, 0, 0, 0)); g = ImageDraw.Draw(glow)
    g.rounded_rectangle((S*.22, S*.12, S*.78, S*.19), S*.02, fill=(90, 230, 255, 255))
    im = Image.alpha_composite(im, glow.filter(ImageFilter.GaussianBlur(S*.02)))
    d = ImageDraw.Draw(im); d.rounded_rectangle((S*.22, S*.125, S*.78, S*.185), S*.02, fill=(140, 240, 255))
    d.rectangle((S*.14, S*.80, S*.86, S*.85), fill=(40, 40, 44))
    return im

big = draw()
sizes = [256, 128, 64, 48, 32, 24, 16]
imgs = []
for s in sizes:
    im = big.resize((s, s), Image.LANCZOS)
    b = io.BytesIO(); im.save(b, "PNG"); imgs.append((s, b.getvalue()))
big.resize((256, 256), Image.LANCZOS).save(sys.argv[2])

# ---- build resource tree: types [3 RT_ICON, 14 RT_GROUP_ICON]
grp = struct.pack("<HHH", 0, 1, len(imgs))
for i, (s, data) in enumerate(imgs):
    w = 0 if s >= 256 else s
    grp += struct.pack("<BBBBHHIH", w, w, 0, 0, 1, 32, len(data), i + 1)
leaves = [(3, i + 1, data) for i, (s, data) in enumerate(imgs)] + [(14, 1, grp)]

def dirhdr(n): return struct.pack("<IIHHHH", 0, 0, 0, 0, 0, n)
types = {}
for t, nid, data in leaves: types.setdefault(t, []).append((nid, data))
tids = sorted(types)
# layout: root dir, type dirs, name dirs (lang level), data entries, data
off = 16 + 8*len(tids)
type_dir_off = {}
for t in tids: type_dir_off[t] = off; off += 16 + 8*len(types[t])
lang_dir_off = {}
for t in tids:
    for nid, _ in types[t]: lang_dir_off[(t, nid)] = off; off += 16 + 8
entry_off = {}
for t in tids:
    for nid, _ in types[t]: entry_off[(t, nid)] = off; off += 16
data_off = {}
for t in tids:
    for nid, data in types[t]:
        off = (off + 7) & ~7; data_off[(t, nid)] = off; off += len(data)
buf = bytearray(off)
def put(o, b): buf[o:o+len(b)] = b
put(0, dirhdr(len(tids)))
for i, t in enumerate(tids): put(16 + 8*i, struct.pack("<II", t, type_dir_off[t] | 0x80000000))
for t in tids:
    o = type_dir_off[t]; put(o, dirhdr(len(types[t])))
    for i, (nid, _) in enumerate(types[t]): put(o + 16 + 8*i, struct.pack("<II", nid, lang_dir_off[(t, nid)] | 0x80000000))
relocs = []
for t in tids:
    for nid, data in types[t]:
        o = lang_dir_off[(t, nid)]; put(o, dirhdr(1)); put(o + 16, struct.pack("<II", 0x0409, entry_off[(t, nid)]))
        e = entry_off[(t, nid)]; put(e, struct.pack("<IIII", data_off[(t, nid)], len(data), 0, 0)); relocs.append(e)
        put(data_off[(t, nid)], data)
raw = bytes(buf)
# ---- COFF object
hdr_size, sec_size = 20, 40
raw_ptr = hdr_size + sec_size
rel_ptr = raw_ptr + len(raw)
sym_ptr = rel_ptr + 10*len(relocs)
coff = struct.pack("<HHIIIHH", 0x8664, 1, 0, sym_ptr, 1, 0, 0)
sec = b".rsrc\0\0\0" + struct.pack("<IIIIIIHHI", 0, 0, len(raw), raw_ptr, rel_ptr, 0, len(relocs), 0, 0x40000040)
rel = b"".join(struct.pack("<IIH", r, 0, 3) for r in relocs)   # IMAGE_REL_AMD64_ADDR32NB -> symbol 0 (.rsrc)
sym = b".rsrc\0\0\0" + struct.pack("<IhHBB", 0, 1, 0, 3, 0)
strtab = struct.pack("<I", 4)
open(sys.argv[1], "wb").write(coff + sec + raw + rel + sym + strtab)
print("ok", len(raw), "bytes of resources,", len(relocs), "relocs")
