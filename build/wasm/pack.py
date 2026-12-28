"""Package runtime files without bundling the screenpack's editable sources."""
import sys
from pathlib import Path
from zipfile import ZipFile, ZIP_DEFLATED

SCREENPACK_DIRS = ("chars", "data", "font", "sound", "stages", "video")
GAME_DIRS = SCREENPACK_DIRS + ("external", "modules", "music")


def is_link(path):
    return path.is_symlink() or (hasattr(path, "is_junction") and path.is_junction())


def collect(files, root, dirs):
    def visit(folder):
        for path in folder.iterdir():
            if path.name.startswith(".") or is_link(path):
                continue
            if path.is_dir():
                visit(path)
            elif path.is_file():
                files[path.relative_to(root).as_posix()] = path

    for directory in dirs:
        folder = root / directory
        if folder.is_dir() and not is_link(folder):
            visit(folder)


def collect_game(files, root, dirs):
    collect(files, root, dirs)
    # Author defaults override the embedded settings. Player settings live in save/.
    config = root / "resources/defaultConfig.ini"
    if config.is_file() and not is_link(config.parent) and not is_link(config):
        files["resources/defaultConfig.ini"] = config


def main(output, content, screenpack):
    files = {}
    if content:
        root = Path(content).resolve()
        if root in Path(output).resolve().parents:
            sys.exit("The game directory must not contain the Web build output.")
        collect_game(files, root, GAME_DIRS)
        if not files:
            sys.exit("The game directory has no files to package.")
    else:
        collect(files, Path("."), ["data", "external", "font"])
        if screenpack:
            collect_game(files, Path(screenpack), SCREENPACK_DIRS)
        files["data/system.base.def"] = Path("src/resources/defaultMotif.ini")

    # The browser loader reads the classic ZIP central directory.
    with ZipFile(output, "w", compression=ZIP_DEFLATED, allowZip64=False) as archive:
        for name in sorted(files):
            archive.write(files[name], name)


if __name__ == "__main__":
    main(*sys.argv[1:])
