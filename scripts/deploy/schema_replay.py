"""Prove a New API rollout on disposable PostgreSQL databases, without production access."""
import base64
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tempfile

from deploy_new_api import COLUMN, IDENTIFIER, expansion_sql
from kamal_deploy import GaplessError
from schema_fingerprint import fingerprint

HERE = Path(__file__).resolve().parent
TABLE = re.compile(rf'^CREATE TABLE public\.({IDENTIFIER}) \(\n((?:    [^\n]+\n)+)\);$', re.M)


def require(condition, reason):
    if not condition:
        raise GaplessError(reason)


def additions(before, after):
    """Removing just the new plain columns must reproduce the entire original dump."""
    if before == after:
        return []
    tables = {name: body.split(',\n') for name, body in TABLE.findall(before)}
    columns = []

    def without_new_columns(match):
        table, body = match.groups()
        require(table in tables, f'New table {table} needs migration review')
        original = {line.strip().split()[0] for line in tables[table]}
        retained = []
        for line in body.rstrip('\n').split(',\n'):
            definition = line.strip()
            if definition.split()[0] in original:
                retained.append(line)
            else:
                require(COLUMN.fullmatch(definition), f'Unsupported addition to {table}')
                columns.append([table, definition])
        return f'CREATE TABLE public.{table} (\n' + ',\n'.join(retained) + '\n);'

    require(TABLE.sub(without_new_columns, after) == before and columns,
            'Existing columns, constraints, indexes or other database objects changed')
    return columns


def protected_inputs(root):
    # Empty databases cannot prove data-dependent backfills or dependency changes safe.
    paths = [root / 'go.mod', root / 'go.sum', root / 'model/main.go']
    for path in (root / 'model').rglob('*.go'):
        if path.name.endswith('_test.go'):
            continue
        if 'migrat' in path.name or re.search(
                rb'(?m)^func (?:[mM]igrate|InitializeUserAuthVersions|InitializeExternalIdentityClaims|EnsureLegacyAccessTokenRetireAt)|'
                rb'\.(?:AutoMigrate|Migrator)\(|(?i:\b(?:ALTER|DROP|CREATE)\s+(?:TABLE|INDEX)\b)', path.read_bytes()):
            paths.append(path)
    return {path.relative_to(root): path.read_bytes() for path in paths}


def export(revision, dest, env):
    dest.mkdir()
    with subprocess.Popen(['git', 'archive', revision], stdout=subprocess.PIPE, env=env) as archive:
        subprocess.run(['tar', '-xf', '-', '-C', dest], stdin=archive.stdout, check=True, env=env)
        require(archive.wait() == 0, 'Failed to export revision')
    probe = dest / 'model/zz_release_schema_test.go'
    require(not probe.exists() and not probe.is_symlink(), 'Probe path already exists')
    shutil.copyfile(HERE / 'testdata/schema_probe_test.go', probe)
    return fingerprint(dest, 'new-api')


def replay(work, env):
    pg = Path(subprocess.check_output(['pg_config', '--bindir'], text=True, env=env).strip())
    cluster = work / 'data'
    conn = ['-h', str(work), '-p', '55436', '-U', 'review']

    def run(*cmd, cwd=work, **kwargs):
        return subprocess.run(cmd, check=True, cwd=cwd, env=env, text=True, capture_output=True,
                              timeout=600, **kwargs).stdout

    def dump(db):
        text = run(pg / 'pg_dump', *conn, '--schema-only', '--no-owner', '--no-privileges', db)
        require(all(f'CREATE TABLE public.{name} (' in text for name in ('users', 'logs', 'options')),
                'Incomplete migration result')
        # pg_dump randomizes these two psql guard tokens on every invocation.
        return re.sub(r'(?m)^\\(?:un)?restrict [a-zA-Z0-9]+\n', '', text)

    def migrate(src):
        log = run('go', 'test', '-mod=readonly', '-count=1', '-run', '^TestIsolatedReleaseSchema$',
                  '-timeout=120s', '-v', './model', cwd=src)
        require('--- PASS: TestIsolatedReleaseSchema ' in log, 'Migration probe did not run')
        return dump('clean'), dump('upgrade')

    try:
        run(pg / 'initdb', '--locale=C', '-E', 'UTF8', '--auth-local=trust', '--auth-host=reject',
            '-U', 'review', '-D', cluster)
        run(pg / 'pg_ctl', '-D', cluster, '-l', work / 'postgres.log', '-o',
            f"-c listen_addresses='' -k {work} -p 55436", '-w', 'start')
        for db in ('clean', 'upgrade'):
            run(pg / 'createdb', *conn, db)
        before, duplicate = migrate(work / 'base')
        require(before == duplicate, 'Baseline migrations are not deterministic')
        run(pg / 'createdb', *conn, '-T', 'clean', 'trial')
        run(pg / 'dropdb', *conn, 'clean')
        run(pg / 'createdb', *conn, 'clean')
        clean, upgrade = migrate(work / 'target')
        columns = additions(before, upgrade)
        require(sorted(columns) == sorted(additions(before, clean)), 'Fresh install and upgrade disagree')
        sql = expansion_sql(columns)
        if sql:
            # Run the exact production transaction twice, including the retry path.
            for _ in range(2):
                run(pg / 'psql', *conn, '-X', '-v', 'ON_ERROR_STOP=1', 'trial', input=sql)
                require(dump('trial') == upgrade, 'Expansion differs from the application migration')
        require(migrate(work / 'target') == (clean, upgrade), 'Schema changed on repeated startup')
        return columns
    finally:
        if (cluster / 'postmaster.pid').exists():
            run(pg / 'pg_ctl', '-D', cluster, '-m', 'fast', '-w', 'stop')


def compare(base, target):
    require(all(re.fullmatch('[a-f0-9]{40}', rev) for rev in (base, target)), 'Missing trusted commit IDs')
    subprocess.run(['git', 'merge-base', '--is-ancestor', base, target], check=True)
    env = {key: os.environ[key] for key in ('HOME', 'PATH', 'TMPDIR', 'GOROOT', 'GOPATH', 'GOCACHE',
                                           'GOMODCACHE', 'SDKROOT') if key in os.environ}
    with tempfile.TemporaryDirectory(prefix='newapi-pg.', dir='/tmp') as tmp:
        work = Path(tmp)
        env.update(GOWORK='off', LC_ALL='C', REPLAY_SOCKET=tmp)
        inputs = [export(base, work / 'base', env), export(target, work / 'target', env)]
        if inputs[0] == inputs[1]:
            return None
        require(protected_inputs(work / 'base') == protected_inputs(work / 'target'),
                'Dependencies or explicit migration code changed')
        return {'revisions': [base, target], 'inputs': inputs, 'columns': replay(work, env)}


if __name__ == '__main__':
    os.umask(0o077)
    try:
        result = compare(*sys.argv[1:])
    except GaplessError as exc:
        print(f'::warning::Review required. {exc}. No automatic schema plan issued.')
        if 'GITHUB_STEP_SUMMARY' in os.environ:
            with open(os.environ['GITHUB_STEP_SUMMARY'], 'a') as summary:
                print(f'### Database review required\n{exc}. Check the migration before allowing overlap.', file=summary)
    except subprocess.CalledProcessError as exc:
        print(f'::error::{Path(exc.cmd[0]).name} failed. No automatic schema plan issued.')
        print((exc.stderr or exc.stdout or '')[-1600:], file=sys.stderr)
        raise
    else:
        if result is None:
            print('Source fingerprints match. The deployment will verify both image labels.')
        else:
            print('PostgreSQL replay passed', result['revisions'], result['columns'], flush=True)
            if 'GITHUB_STEP_SUMMARY' in os.environ:
                with open(os.environ['GITHUB_STEP_SUMMARY'], 'a') as summary:
                    print(f'### PostgreSQL replay passed\n`{sys.argv[1][:12]}` → `{sys.argv[2][:12]}`', file=summary)
                    print(f"\nCompatible new columns: {len(result['columns'])}", file=summary)
                    for table, definition in result['columns']:
                        print(f'- `{table}.{definition}`', file=summary)
            if 'GITHUB_OUTPUT' in os.environ:
                encoded = base64.b64encode(json.dumps(result).encode()).decode()
                with open(os.environ['GITHUB_OUTPUT'], 'a') as output:
                    print(f'plan={encoded}', file=output)
