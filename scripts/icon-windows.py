from pathlib import Path
import struct
import subprocess
import tempfile


def png_tiles(icns):
    data = icns.read_bytes()
    if data[:4] != b"icns":
        raise ValueError("invalid ICNS header")
    sizes = {32, 64, 128, 256}
    frames = {}
    offset = 8
    while offset < len(data):
        _, length = struct.unpack_from(">4sI", data, offset)
        if length < 8 or offset + length > len(data):
            raise ValueError("invalid ICNS tile")
        tile = data[offset + 8 : offset + length]
        if tile.startswith(b"\x89PNG\r\n\x1a\n"):
            width, height = struct.unpack_from(">II", tile, 16)
            if width == height and width in sizes:
                frames[width] = tile
        offset += length
    if frames.keys() != sizes:
        raise ValueError("missing app icon sizes")
    return frames


def ico_bytes(frames):
    header = struct.pack("<HHH", 0, 1, len(frames))
    directory = bytearray()
    content = bytearray()
    offset = len(header) + 16 * len(frames)
    for size, tile in sorted(frames.items()):
        dimension = size if size < 256 else 0
        directory += struct.pack("<BBBBHHII", dimension, dimension, 0, 0, 1, 32, len(tile), offset)
        content += tile
        offset += len(tile)
    return header + directory + content


def main():
    root = Path(__file__).resolve().parent.parent
    app = root / "cmd" / "asx-app"
    frames = png_tiles(root / "scripts" / "asx.icns")
    with tempfile.TemporaryDirectory() as temp:
        work = Path(temp)
        (work / "asx.ico").write_bytes(ico_bytes(frames))
        (work / "icon.rc").write_text('3 ICON "asx.ico"\n32512 ICON "asx.ico"\n', encoding="ascii")
        subprocess.run(["llvm-rc", "/FO", "icon.res", "icon.rc"], cwd=work, check=True)
        for arch, machine in (("amd64", "X64"), ("arm64", "ARM64")):
            output = app / f"icon_windows_{arch}.syso"
            subprocess.run(["cvtres", "/NOLOGO", f"/MACHINE:{machine}", "/OUT:icon.obj", "icon.res"], cwd=work, check=True)
            subprocess.run(["llvm-objcopy", "--strip-symbol=@comp.id", "--strip-symbol=@feat.00", "--remove-section=.debug$S", "icon.obj", str(output)], cwd=work, check=True)
    (app / "app-icon.png").write_bytes(frames[64])


if __name__ == "__main__":
    main()
