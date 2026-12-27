"""Offline SQLite migration. Stop writes and block static access to orig/ before --apply."""
import argparse
import hashlib
import re
import shutil
import sqlite3
from pathlib import Path

PREFIX = "/images/covers/volume/"


def digest(path):
    return hashlib.sha256(path.read_bytes()).digest()


def extension(path):
    with path.open("rb") as image:
        head = image.read(12)
    if head.startswith(b"\xff\xd8\xff"):
        return ".jpg"
    if head.startswith(b"\x89PNG\r\n\x1a\n"):
        return ".png"
    if head.startswith(b"RIFF") and head[8:12] == b"WEBP":
        return ".webp"
    raise ValueError(f"Unsupported image: {path}")


def migrate(db, images, backup):
    volumes = images / "covers/volume"
    private = images / "private"
    origins = private / "illustrations/volume"
    if not private.exists():
        print("No legacy directory. Nothing to migrate.")
        return
    if not origins.is_dir() or not volumes.is_dir():
        raise ValueError("Expected images/private/illustrations/volume and images/covers/volume")
    if any(p.is_symlink() for root in (volumes, private) for p in [root, *root.rglob("*")]):
        raise ValueError("Unexpected symlink in image tree")

    files = {}
    changes = []
    hashes = set()
    seen = set()
    db.execute("BEGIN IMMEDIATE" if backup else "BEGIN")
    rows = db.execute("SELECT id,book_id,volume_id,file_id,orig_size,disp_size FROM volume_illustration")
    for key, book, volume, old, orig_size, disp_size in rows:
        name = re.sub(r"^legacy-", "", old)
        if not re.fullmatch(r"[A-Za-z0-9_-]{1,32}", name) or (book, name) in seen:
            raise ValueError(f"Invalid or conflicting file ID: {book}/{old}")
        seen.add((book, name))
        base = Path(str(book), str(volume))
        source = origins / base / (old + ".orig")
        display = base / "illustrations" / (old + ".webp")
        new_display = display.with_name(name + ".webp")
        if source.stat().st_size != orig_size or (volumes / display).stat().st_size != disp_size:
            raise ValueError(f"Size mismatch: {source} or {display}")
        if extension(volumes / display) != ".webp":
            raise ValueError(f"Expected WebP: {display}")
        files[source] = base / "orig" / (name + extension(source))
        files[volumes / display] = new_display
        hashes.add((str(book), digest(source)))
        if name != old:
            changes.append((key, name, PREFIX + str(display), PREFIX + str(new_display)))

    unknown = [p for p in private.rglob("*") if p.is_file() and p.name != ".DS_Store" and p not in files]
    if unknown:
        raise ValueError(f"Unregistered original: {unknown[0]}")
    refs = {row[0].split("?")[0] for row in db.execute(
        "SELECT cover FROM volume WHERE cover <> '' UNION SELECT cover FROM book WHERE cover <> ''")}
    fallback = {f"{b}/{v}" for b,v in db.execute(
        "SELECT book_id,id FROM volume WHERE coalesce(cover,'')='' AND NOT EXISTS "
        "(SELECT 1 FROM volume_illustration WHERE volume_id=volume.id)")}
    duplicates = 0
    for path in volumes.rglob("*"):
        if not path.is_file() or path in files:
            continue
        rel = path.relative_to(volumes)
        # Only omit byte-identical standalone covers with no remaining database reference.
        if (re.fullmatch(r"\d+/\d+\.(jpg|png|webp)", str(rel)) and PREFIX + str(rel) not in refs
                and str(rel.with_suffix("")) not in fallback and (rel.parts[0], digest(path)) in hashes):
            duplicates += 1
        else:
            files[path] = rel

    print(f"{len(seen)} originals, {len(changes)} renames, {duplicates} redundant standalone covers")
    if not backup:
        db.rollback()
        return
    if backup == images or images in backup.parents:
        raise ValueError("Keep the backup outside the image root")
    backup.mkdir(mode=0o700, parents=True, exist_ok=False)
    stage = backup / "staged"
    for source, rel in files.items():
        dest = stage / rel
        dest.parent.mkdir(parents=True, exist_ok=True)
        with source.open("rb") as src, dest.open("xb") as out:
            shutil.copyfileobj(src, out)
        if rel.parent.name == "orig":
            dest.parent.chmod(0o700)
            dest.chmod(0o600)
        if digest(source) != digest(dest):
            raise IOError(f"Copy verification failed: {source}")

    # Preserve row IDs and all titles, captions and ordering. Only rewrite exact display URLs.
    with (backup / "restore.sql").open("w") as sql:
        sql.write("BEGIN;\n")
        for key, name, old_url, new_url in changes:
            sql.write(f"UPDATE volume_illustration SET file_id='legacy-{name}' WHERE id={key};\n")
            sql.write(f"UPDATE volume SET cover='{old_url}' || substr(cover,{len(new_url)+1}) "
                      f"WHERE cover='{new_url}' OR instr(cover,'{new_url}?')=1;\n")
            db.execute("UPDATE volume_illustration SET file_id=? WHERE id=?", (name, key))
            db.execute("UPDATE volume SET cover=? || substr(cover,?) WHERE cover=? OR instr(cover,?)=1",
                       (new_url, len(old_url)+1, old_url, old_url+"?"))
        sql.write("COMMIT;\n")
    moves = []
    try:
        for src, dst in [(volumes, backup / "old-volume"), (stage, volumes),
                         (private, backup / "old-originals")]:
            src.rename(dst)
            moves.append((dst, src))
        db.commit()
    except BaseException:
        db.rollback()
        for src, dst in reversed(moves):
            src.rename(dst)
        raise
    print(f"Migration complete. Backup: {backup}")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("database", type=Path)
    parser.add_argument("images", type=Path)
    parser.add_argument("--apply", metavar="NEW_BACKUP_DIR", type=Path)
    args = parser.parse_args()
    mode = "rw" if args.apply else "ro"
    with sqlite3.connect(args.database.resolve().as_uri() + "?mode=" + mode, uri=True) as conn:
        migrate(conn, args.images.resolve(), args.apply and args.apply.resolve())
