import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { test } from 'node:test';
import { copyFileSync, existsSync, mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

test('local startup requires the fixed PostgreSQL connection file', t => {
  const root = mkdtempSync(join(tmpdir(), 'recorder-local-start-'));
  t.after(() => rmSync(root, { force: true, recursive: true }));
  mkdirSync(join(root, 'scripts'));
  const launcher = join(root, 'scripts', 'run-local.sh');
  copyFileSync(new URL('./run-local.sh', import.meta.url), launcher);
  mkdirSync(join(root, 'deploy', 'development'), { recursive: true });
  copyFileSync(new URL('../deploy/development/runtime.env', import.meta.url), join(root, 'deploy', 'development', 'runtime.env'));
  mkdirSync(join(root, 'data', 'postgres'), { recursive: true });

  for (const [overrides, expected] of [
    [{}, 'recorder.local_postgres_dsn_missing'],
    [{ DATABASE_DRIVER: 'sqlite' }, 'recorder.local_database_invalid'],
    [{ APP_DB_PATH: '/some/runtime.db' }, 'recorder.local_database_invalid'],
    [{ DATABASE_DSN_FILE: '/other/.runtime-dsn' }, 'recorder.local_database_invalid'],
    [{ DATABASE_MIGRATION_MODE: 'apply' }, 'recorder.local_database_invalid'],
    [{ DATABASE_URL: 'postgres://localhost/other' }, 'recorder.local_database_invalid'],
    [{ DATABASE_SCHEMA: 'other' }, 'recorder.local_database_invalid'],
    [{ DATABASE_SCHEMA: 'public' }, 'recorder.local_database_invalid'],
    [{ RECORDER_AUDIO_DIR: 'data/audio' }, 'recorder.local_storage_invalid'],
    [{ RECORDER_AUDIO_DIR: 'data/postgres/audio' }, 'recorder.local_storage_invalid'],
    [{ UPLOAD_DIR: 'data/uploads' }, 'recorder.local_storage_invalid'],
    [{ HTTP_PUBLIC_ADDR: '127.0.0.1:8022' }, 'recorder.local_listener_invalid'],
  ]) {
    if (expected !== 'recorder.local_postgres_dsn_missing') {
      writeFileSync(join(root, 'data', 'postgres', '.runtime-dsn'), 'postgres://localhost/praxis_recorder');
    }
    const result = spawnSync('bash', [launcher], {
      cwd: root,
      env: { PATH: process.env.PATH, ...overrides },
      encoding: 'utf8',
    });
    assert.equal(result.status, 1, result.stderr);
    assert.equal(JSON.parse(result.stderr).error_code, expected);
    assert.equal(existsSync(join(root, 'data', 'runtime.db')), false);
    assert.equal(existsSync(join(root, 'data', 'audio')), false);
  }
});
