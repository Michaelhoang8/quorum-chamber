"""Record existing CUA captures; this script never captures or renders a browser."""

from datetime import datetime, timezone
import hashlib
import json
from pathlib import Path
import struct

ROOT = Path(__file__).resolve().parents[1]
CAPTIONS = {
    "replicas": "Initial live three-process observation: n1 leader, term 2, applied index 16 and 13 fictional logical receipts.",
    "snapshot": "Root used the live control to persist n3's snapshot at index 16.",
    "partition": "Four directed routes involving n1 blocked; connected majority elected n3 in term 3.",
    "minority-rejected": "The isolated n1 rejected browser-review/release-1 before log admission; the exact request remains available for retry.",
    "unknown-outcome": "The actual qa.retry reply connection was closed after commitment; UI keeps the original request identity as unknown.",
    "exact-retry": "Exact retry resolves the same qa.retry receipt at original index 19/version 1, without applying twice.",
    "lagging-registers": "During partition, the majority shows 15 receipts while n1 remains at 13; actual register observations differ.",
    "converged-registers": "After healing, all three actual register projections converge.",
    "logged-read": "After n1 process restart, a logged read returns qa.retry version 1 at original index 21.",
    "attempt-journal": "Live controller history shows committed, rejected and unknown outcomes and the actual recovery controls.",
    "mobile": "Requested 390x844 viewport, document/client width 375 with no page overflow; loaded local fonts.",
}


def dimensions(data):
    if data[:2] != b"\xff\xd8":
        raise ValueError("Expected JPEG")
    offset = 2
    while offset < len(data):
        if data[offset] != 255:
            raise ValueError("Invalid JPEG marker")
        while data[offset] == 255:
            offset += 1
        marker = data[offset]
        offset += 1
        if marker in (0xD8, 0xD9) or 0xD0 <= marker <= 0xD7:
            continue
        length = struct.unpack_from(">H", data, offset)[0]
        if marker in (0xC0, 0xC1, 0xC2):
            height, width = struct.unpack_from(">HH", data, offset + 3)
            return width, height
        offset += length
    raise ValueError("JPEG dimensions not found")


def main():
    images = []
    for stem, caption in CAPTIONS.items():
        path = ROOT / "docs/screenshots" / (stem + ".jpg")
        data = path.read_bytes()
        width, height = dimensions(data)
        images.append(
            {
                "path": path.relative_to(ROOT).as_posix(),
                "sha256": hashlib.sha256(data).hexdigest(),
                "bytes": len(data),
                "width": width,
                "height": height,
                "file_written_utc": datetime.fromtimestamp(
                    path.stat().st_mtime, timezone.utc
                ).isoformat(),
                "capture_tool": "Root CUA browser screenshot",
                "requested_viewport": [390, 844] if stem == "mobile" else [1280, 720],
                "workflow": caption,
            }
        )
    report = {
        "recorded_at_utc": datetime.now(timezone.utc).isoformat(),
        "scope": "Existing actual running-app CUA screenshots. Filesystem timestamps are file-save times, not independent interaction timestamps. Full-page JPEG dimensions can exceed the requested viewport.",
        "images": images,
    }
    (ROOT / "docs/validation/screenshots.json").write_text(
        json.dumps(report, indent=2) + "\n", encoding="utf-8", newline="\n"
    )
    print(f"Verified {len(images)} existing JPEG files")


if __name__ == "__main__":
    main()
