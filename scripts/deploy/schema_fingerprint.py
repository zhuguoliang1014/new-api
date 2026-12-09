#!/usr/bin/env python3
"""Emit a deterministic compatibility identifier for schema/dependency inputs."""
import hashlib
from pathlib import Path
import sys


def fingerprint(root, service):
    root = Path(root)
    patterns = {'new-api': ['model/**/*.go', 'go.mod', 'go.sum'],
                'sub2api': ['backend/migrations/**/*.sql', 'backend/ent/schema/**/*.go',
                            'backend/go.mod', 'backend/go.sum']}[service]
    paths = sorted({p for pattern in patterns for p in root.glob(pattern)
                    if p.is_file() and not p.name.endswith('_test.go')})
    if not paths:
        raise ValueError('No schema inputs found')
    digest = hashlib.sha256()
    for path in paths:
        digest.update(path.relative_to(root).as_posix().encode() + b'\0')
        digest.update(path.read_bytes() + b'\0')
    return digest.hexdigest()


if __name__ == '__main__':
    print(fingerprint(Path.cwd(), sys.argv[1]))
