#!/usr/bin/env python3
"""Generate cmd/swarm-bridge/rsrc_windows_amd64.syso: a COFF object with the app icon
(RT_GROUP_ICON + RT_ICON) and version info (RT_VERSION) that the Go linker embeds into the
Windows executable. Pure Python, no third-party modules, so the Go build stays dependency-free.

Usage: python3 scripts/gen_winres.py [docs/assets/icon.ico] [version]
"""
import os, struct, sys

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
ICO = sys.argv[1] if len(sys.argv) > 1 else os.path.join(ROOT, "docs", "assets", "icon.ico")
VERSION = sys.argv[2] if len(sys.argv) > 2 else "0.0.0"
OUT = os.path.join(ROOT, "cmd", "swarm-bridge", "rsrc_windows_amd64.syso")

RT_ICON, RT_GROUP_ICON, RT_VERSION = 3, 14, 16
LANG = 0x0409


def read_ico(path):
    data = open(path, "rb").read()
    _, typ, count = struct.unpack_from("<HHH", data, 0)
    assert typ == 1, "not an .ico file"
    images = []
    for i in range(count):
        w, h, colors, _, planes, bpp, size, off = struct.unpack_from("<BBBBHHII", data, 6 + 16 * i)
        images.append(((w, h, colors, planes, bpp), data[off:off + size]))
    return images


def vs_block(key, value=b"", children=b"", text=False):
    """One VS_VERSIONINFO-style block: wLength, wValueLength, wType, szKey, padding, Value, padding, Children."""
    k = (key + "\0").encode("utf-16-le")
    head_len = 6 + len(k)
    pad1 = (4 - head_len % 4) % 4
    body = value + b"\0" * ((4 - len(value) % 4) % 4)
    value_len = len(value) // 2 if text else len(value)
    total = head_len + pad1 + len(body) + len(children)
    return struct.pack("<HHH", total, value_len, 1 if text else 0) + k + b"\0" * pad1 + body + children


def version_resource(ver):
    nums = [int(x) for x in (ver.split("-")[0].split(".") + ["0", "0", "0"])[:3]] + [0]
    ms, ls = (nums[0] << 16) | nums[1], (nums[2] << 16) | nums[3]
    fixed = struct.pack("<13I", 0xFEEF04BD, 0x00010000, ms, ls, ms, ls, 0x3F, 0, 0x40004, 1, 0, 0, 0)
    strings = [("CompanyName", "Swarm Bridge contributors"), ("FileDescription", "Swarm Bridge"),
               ("FileVersion", ver), ("InternalName", "swarm-bridge"), ("LegalCopyright", "MIT License"),
               ("OriginalFilename", "swarm-bridge.exe"), ("ProductName", "Swarm Bridge"), ("ProductVersion", ver)]
    kids = b"".join(vs_block(k, (v + "\0").encode("utf-16-le"), text=True) for k, v in strings)
    table = vs_block("040904B0", children=kids, text=True)
    sfi = vs_block("StringFileInfo", children=table, text=True)
    var = vs_block("Translation", struct.pack("<HH", LANG, 1200))
    vfi = vs_block("VarFileInfo", children=var, text=True)
    return vs_block("VS_VERSION_INFO", fixed, sfi + vfi)


def build(resources):
    """resources: {type_id: {name_id: bytes}} -> (section bytes, reloc offsets)."""
    types = sorted(resources)
    dirs, entries = [], []  # layout pass
    # Level sizes
    size = 16 + 8 * len(types)
    name_dirs = {}
    for t in types:
        name_dirs[t] = size
        size += 16 + 8 * len(resources[t])
    lang_dirs = {}
    for t in types:
        for n in sorted(resources[t]):
            lang_dirs[(t, n)] = size
            size += 16 + 8
    data_entries = {}
    for t in types:
        for n in sorted(resources[t]):
            data_entries[(t, n)] = size
            size += 16
    blobs = {}
    for t in types:
        for n in sorted(resources[t]):
            size = (size + 7) & ~7
            blobs[(t, n)] = size
            size += len(resources[t][n])
    sec = bytearray(size)
    relocs = []

    def dir_header(off, n_ids):
        struct.pack_into("<IIHHHH", sec, off, 0, 0, 0, 0, 0, n_ids)

    dir_header(0, len(types))
    for i, t in enumerate(types):
        struct.pack_into("<II", sec, 16 + 8 * i, t, 0x80000000 | name_dirs[t])
        names = sorted(resources[t])
        dir_header(name_dirs[t], len(names))
        for j, n in enumerate(names):
            struct.pack_into("<II", sec, name_dirs[t] + 16 + 8 * j, n, 0x80000000 | lang_dirs[(t, n)])
            dir_header(lang_dirs[(t, n)], 1)
            struct.pack_into("<II", sec, lang_dirs[(t, n)] + 16, LANG, data_entries[(t, n)])
            blob = resources[t][n]
            struct.pack_into("<IIII", sec, data_entries[(t, n)], blobs[(t, n)], len(blob), 0, 0)
            relocs.append(data_entries[(t, n)])  # OffsetToData is an RVA -> ADDR32NB relocation
            sec[blobs[(t, n)]:blobs[(t, n)] + len(blob)] = blob
    return bytes(sec), relocs


def coff(section, relocs):
    hdr, sh = 20, 40
    raw_off = hdr + sh
    reloc_off = raw_off + len(section)
    sym_off = reloc_off + 10 * len(relocs)
    out = struct.pack("<HHIIIHH", 0x8664, 1, 0, sym_off, 1, 0, 0)
    out += struct.pack("<8sIIIIIIHHI", b".rsrc", 0, 0, len(section), raw_off, reloc_off, 0, len(relocs), 0, 0x40000040)
    out += section
    for r in relocs:
        out += struct.pack("<IIH", r, 0, 3)  # IMAGE_REL_AMD64_ADDR32NB against symbol 0 (.rsrc)
    out += struct.pack("<8sIhHBB", b".rsrc", 0, 1, 0, 3, 0)
    out += struct.pack("<I", 4)  # empty string table
    return out


def main():
    images = read_ico(ICO)
    icons = {i + 1: blob for i, (_, blob) in enumerate(images)}
    group = struct.pack("<HHH", 0, 1, len(images))
    for i, ((w, h, colors, planes, bpp), blob) in enumerate(images):
        group += struct.pack("<BBBBHHIH", w, h, colors, 0, planes or 1, bpp or 32, len(blob), i + 1)
    section, relocs = build({RT_ICON: icons, RT_GROUP_ICON: {1: group}, RT_VERSION: {1: version_resource(VERSION)}})
    open(OUT, "wb").write(coff(section, relocs))
    print(f"wrote {os.path.relpath(OUT, ROOT)} ({len(images)} icon sizes, version {VERSION})")


if __name__ == "__main__":
    main()
