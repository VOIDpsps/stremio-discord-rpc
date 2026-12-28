# Builds a COFF object (.syso) with RT_ICON + RT_GROUP_ICON (+ RT_MANIFEST)
# resources for the Go linker, from a .ico file. amd64 only.
import struct, sys

ico_path, out_path = sys.argv[1], sys.argv[2]
manifest = open(sys.argv[3], "rb").read() if len(sys.argv) > 3 else None
data = open(ico_path, "rb").read()
_, typ, count = struct.unpack_from("<HHH", data, 0)
assert typ == 1
images, group = [], b""
for i in range(count):
    w, h, cc, _, planes, bpp, size, off = struct.unpack_from("<BBBBHHII", data, 6 + 16 * i)
    images.append(data[off:off + size])
    group += struct.pack("<BBBBHHIH", w, h, cc, 0, planes or 1, bpp or 32, size, i + 1)
group = struct.pack("<HHH", 0, 1, count) + group

# resources: {type: [(id, bytes)]}, ids ascending
res = {3: [(i + 1, b) for i, b in enumerate(images)], 14: [(1, group)]}
if manifest:
    res[24] = [(1, manifest)]
LANG = 0x0409

# Layout: root dir, type dirs, name dirs (one lang each), data entries, data.
def dir_hdr(n):
    return struct.pack("<IIHHHH", 0, 0, 0, 0, 0, n)

types = sorted(res)
root_size = 16 + 8 * len(types)
type_dirs_off, off = {}, root_size
for t in types:
    type_dirs_off[t] = off
    off += 16 + 8 * len(res[t])
name_dirs_off = {}
for t in types:
    for rid, _ in res[t]:
        name_dirs_off[(t, rid)] = off
        off += 16 + 8
entry_off = {}
for t in types:
    for rid, _ in res[t]:
        entry_off[(t, rid)] = off
        off += 16
data_off = {}
for t in types:
    for rid, b in res[t]:
        off = (off + 7) & ~7
        data_off[(t, rid)] = off
        off += len(b)
total = (off + 3) & ~3

buf = bytearray(total)
relocs = []
struct.pack_into("<16s", buf, 0, dir_hdr(len(types)))
for i, t in enumerate(types):
    struct.pack_into("<II", buf, 16 + 8 * i, t, 0x80000000 | type_dirs_off[t])
    o = type_dirs_off[t]
    buf[o:o + 16] = dir_hdr(len(res[t]))
    for j, (rid, _) in enumerate(res[t]):
        struct.pack_into("<II", buf, o + 16 + 8 * j, rid, 0x80000000 | name_dirs_off[(t, rid)])
        n = name_dirs_off[(t, rid)]
        buf[n:n + 16] = dir_hdr(1)
        struct.pack_into("<II", buf, n + 16, LANG, entry_off[(t, rid)])
for t in types:
    for rid, b in res[t]:
        e = entry_off[(t, rid)]
        # OffsetToData is an RVA: store the section offset + ADDR32NB reloc.
        struct.pack_into("<IIII", buf, e, data_off[(t, rid)], len(b), 0, 0)
        relocs.append(e)
        d = data_off[(t, rid)]
        buf[d:d + len(b)] = b

# COFF file
hdr_size, sec_size = 20, 40
raw_ptr = hdr_size + sec_size
reloc_ptr = raw_ptr + len(buf)
sym_ptr = reloc_ptr + 10 * len(relocs)
out = bytearray()
out += struct.pack("<HHIIIHH", 0x8664, 1, 0, sym_ptr, 1, 0, 0)
out += struct.pack("<8sIIIIIIHHI", b".rsrc", 0, 0, len(buf), raw_ptr, reloc_ptr, 0,
                   len(relocs), 0, 0x40000040)
out += buf
for r in relocs:
    out += struct.pack("<IIH", r, 0, 3)  # IMAGE_REL_AMD64_ADDR32NB, symbol 0
out += struct.pack("<8sIhHBB", b".rsrc", 0, 1, 0, 3, 0)  # static section symbol
out += struct.pack("<I", 4)  # empty string table
open(out_path, "wb").write(out)
print("syso:", len(out), "bytes,", len(relocs), "resources")
