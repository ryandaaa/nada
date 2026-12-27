#!/usr/bin/env python3
"""Create and check Nada archives (Python standard library only)."""
import os
import plistlib
import stat
import struct
import sys
import zipfile
from pathlib import Path, PurePosixPath

BUNDLE_ID = "io.github.ryandaaa.nada"

def require(condition, reason):
    if not condition:
        raise ValueError(reason)

def macho(data, arch):
    require(data[:4] == b"\xcf\xfa\xed\xfe", "Expected 64-bit little-endian Mach-O")
    cpu, _, filetype, ncmds, sizeofcmds, _, _ = struct.unpack_from("<7I", data, 4)
    require(cpu == {"amd64": 0x01000007, "arm64": 0x0100000c}[arch], "Wrong Mach-O CPU")
    require(filetype == 2, "Mach-O must be executable")
    require(0 < ncmds < 16384 and 32 + sizeofcmds <= len(data), "Malformed load command range")
    off, minimum = 32, 0
    for _ in range(ncmds):
        cmd, size = struct.unpack_from("<II", data, off)
        require(size >= 8 and off + size <= 32 + sizeofcmds, "Malformed load command")
        if cmd == 0x32:
            require(size >= 24, "Malformed build version command")
            platform, minos = struct.unpack_from("<II", data, off+8)
            require(platform == 1, "Mach-O is not macOS")
            minimum = max(minimum, minos)
        elif cmd == 0x24:
            require(size >= 16, "Malformed macOS version command")
            minimum = max(minimum, struct.unpack_from("<I", data, off+8)[0])
        off += size
    require(off == 32+sizeofcmds, "Mismatched Mach-O commands")
    # MyGo 0.11.1 defaults to macOS 12.0. Never lower the actual linked minimum.
    minimum = max(minimum, 12 << 16)
    return ((minimum >> 16) & 0xffff, (minimum >> 8) & 0xff, minimum & 0xff)

def pe(data, expect_icon):
    require(data[:2] == b"MZ", "Not a PE executable")
    peoff = struct.unpack_from("<I", data, 0x3c)[0]
    require(data[peoff:peoff+4] == b"PE\0\0", "Missing PE signature")
    machine, sections = struct.unpack_from("<HH", data, peoff+4)
    require(machine == 0x8664, "Expected Windows amd64 PE")
    optsize, chars = struct.unpack_from("<HH", data, peoff+20)
    opt = peoff+24
    require(struct.unpack_from("<H",data,opt)[0] == 0x20b and chars & 2, "Expected PE32+ EXE")
    require(struct.unpack_from("<H", data, opt+68)[0] == 2, "Expected Windows graphical subsystem")
    if not expect_icon:
        return
    require(optsize >= 136, "Missing PE resource directory")
    rva, size = struct.unpack_from("<II", data, opt+112+2*8)
    require(rva and size, "No embedded resources")
    table = opt+optsize
    roff = None
    for i in range(sections):
        o=table+i*40
        vsize, va, rawsize, raw = struct.unpack_from("<IIII",data,o+8)
        if va <= rva and rva+size <= va+max(vsize,rawsize):
            roff=raw+rva-va
            break
    require(roff is not None and roff+size <= len(data), "Invalid PE resources")
    named, ids = struct.unpack_from("<HH",data,roff+12)
    require(16+8*(named+ids) <= size, "Malformed resource table")
    types=set()
    for i in range(named+ids):
        name, _=struct.unpack_from("<II",data,roff+16+8*i)
        if name & 0x80000000 == 0:
            types.add(name)
    require({3,14,16,24} <= types, "Missing icon/group/version/manifest resources")

def create_plist(app, version, arch):
    minimum = macho((app/"Contents/MacOS/Nada").read_bytes(), arch)
    info = {
        "CFBundleName":"Nada", "CFBundleDisplayName":"Nada",
        "CFBundleIdentifier":BUNDLE_ID,
        "CFBundleVersion":version, "CFBundleShortVersionString":version,
        "CFBundleExecutable":"Nada", "CFBundlePackageType":"APPL",
        "CFBundleInfoDictionaryVersion":"6.0", "CFBundleIconFile":"Nada.icns",
        "CFBundleDevelopmentRegion":"en",
        "LSMinimumSystemVersion":".".join(str(x) for x in minimum),
        "NSPrincipalClass":"NSApplication", "NSHighResolutionCapable":True,
        "NSSupportsAutomaticGraphicsSwitching": True,
        "LSApplicationCategoryType":"public.app-category.music",
        "CFBundleDocumentTypes":[{
            "CFBundleTypeExtensions":["mp3","wav","flac","ogg","oga","aif","aiff","m4a","alac","mp4"],
            "CFBundleTypeName":"Audio file","CFBundleTypeRole":"Viewer","LSHandlerRank":"Alternate"}],
    }
    with (app/"Contents/Info.plist").open("wb") as f:
        plistlib.dump(info,f)
    print("macOS minimum from linked binary / MyGo:", info["LSMinimumSystemVersion"])

def archive(payload, dest, version, osname, arch, expect_icon, sign_mode):
    root = "Nada" if osname=="windows" else "Nada.app"
    require(sorted(p.name for p in payload.iterdir()) == [root], "Unexpected top-level archive entries")
    with zipfile.ZipFile(dest,"x",compression=zipfile.ZIP_DEFLATED,compresslevel=6) as z:
        for path in sorted(payload.rglob("*")):
            relative = path.relative_to(payload)
            require(not path.is_symlink(), f"Refuse symlink: {relative}")
            if path.is_file():
                z.write(path, relative.as_posix())
            else:
                require(path.is_dir(), f"Refuse special file: {relative}")
    with zipfile.ZipFile(dest) as z:
        names=z.namelist()
        require(z.testzip() is None, "ZIP CRC check failed")
        require(len(names)==len(set(names)), "Duplicate archive paths")
        for name in names:
            posix=PurePosixPath(name)
            require(not posix.is_absolute() and ".." not in posix.parts and "\\" not in name and posix.parts[0]==root, "Unsafe archive name")
            require(not stat.S_ISLNK(z.getinfo(name).external_attr>>16), "Symlink in ZIP")
        prefix = root+"/" if osname=="windows" else root+"/Contents/Resources/"
        for filename in ["README.md","OFL.txt","OPEN.txt","licenses/lucide.txt","licenses/mygo@v0.11.1.txt"]:
            require(prefix+filename in names, f"Missing resource {filename}")
        require(any(n.startswith(prefix+"licenses/") and n.endswith(".txt") for n in names), "No licenses")
        binary = root+"/Nada.exe" if osname=="windows" else root+"/Contents/MacOS/Nada"
        # Validate actual payload bytes and its recorded architecture.
        if osname=="windows":
            pe(z.read(binary),expect_icon)
            require(z.read(prefix+"Nada.ico")[:4]==b"\0\0\x01\0", "Missing valid ICO")
        else:
            require(z.getinfo(binary).external_attr>>16 & 0o111, "Mach-O executable mode lost")
            minimum=macho(z.read(binary),arch)
            info=plistlib.loads(z.read(root+"/Contents/Info.plist"))
            require(info["CFBundleExecutable"]=="Nada" and info["CFBundleIdentifier"]==BUNDLE_ID and info["CFBundleVersion"]==version,"Incorrect plist")
            require(info["CFBundleIconFile"]=="Nada.icns", "Incorrect plist icon")
            require(tuple(int(x) for x in info["LSMinimumSystemVersion"].split("."))==minimum, "Incorrect macOS minimum")
            require(z.read(prefix+"Nada.icns")[:4]==b"icns", "Missing valid ICNS")
            if sign_mode=="adhoc":
                require(root+"/Contents/_CodeSignature/CodeResources" in names,"Missing code signing resources")
        print(f"Verified {dest.name}: {len(names)} files, {dest.stat().st_size} bytes; {osname}/{arch}; {sign_mode}")

if __name__=="__main__":
    if sys.argv[1]=="plist":
        _,_,app,version,arch=sys.argv
        create_plist(Path(app),version,arch)
    elif sys.argv[1]=="zip":
        _,_,payload,dest,version,osname,arch,icon,sign_mode=sys.argv
        archive(Path(payload),Path(dest),version,osname,arch,icon=="1",sign_mode)
    else:
        raise ValueError("Unknown command")
