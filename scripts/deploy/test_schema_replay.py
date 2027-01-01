import base64
import json
import os
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

from deploy_new_api import NewAPIRelease, expansion_sql
from kamal_deploy import GaplessError, PROXY_IMAGE, SCHEMA_LABEL
from schema_replay import additions, protected_inputs


OLD = 'a' * 40
NEW = 'b' * 40
INPUTS = ['1' * 64, '2' * 64]
FLAG = ['lottery_configs', 'miss_bonus_from_floor boolean DEFAULT false NOT NULL']
DDL = ('CREATE TABLE public.lottery_configs (\n    id bigint NOT NULL,\n    weight bigint\n);\n'
       'CREATE INDEX ix ON public.lottery_configs (weight);\n')


class ReplayTests(unittest.TestCase):
    def test_column_position_can_differ_between_fresh_and_upgrade(self):
        self.assertEqual(additions(DDL, DDL), [])
        fresh = DDL.replace('    weight', '    ' + FLAG[1] + ',\n    weight')
        upgrade = DDL.replace('weight bigint', 'weight bigint,\n    ' + FLAG[1])
        self.assertEqual(additions(DDL, fresh), [FLAG])
        self.assertEqual(additions(DDL, upgrade), [FLAG])

    def test_reject_other_changes_even_alongside_safe_addition(self):
        plus = DDL.replace('    weight', '    ' + FLAG[1] + ',\n    weight')
        for changed in (plus.replace('weight bigint', 'weight numeric'), plus.replace('id bigint', 'pk bigint'),
                        plus.replace(',\n    weight bigint', ''), plus.replace('CREATE INDEX', 'CREATE UNIQUE INDEX'),
                        plus.replace(' NOT NULL', ''), plus + 'CREATE TABLE public.y (\n    id integer\n);\n',
                        plus.replace('weight bigint', 'weight bigint DEFAULT 2')):
            with self.subTest(changed=changed), self.assertRaises(GaplessError):
                additions(DDL, changed)

    def test_only_simple_columns_reach_sql(self):
        for table, definition in [('a.b', 'field text'), ('users', 'id bigint NOT NULL'),
                                  ('x', 'v boolean DEFAULT 1'), ('x', 'v text DEFAULT now()'),
                                  ('x', 'v integer DEFAULT 1.5'), ('x', 'v text; DROP TABLE users'),
                                  ('x', 'v text UNIQUE'), ('x', 'v text\n'), ('x', 'v text DEFAULT true')]:
            with self.subTest(definition=definition), self.assertRaises(GaplessError):
                expansion_sql([[table, definition]])
        self.assertEqual(expansion_sql([]), '')
        sql = expansion_sql([FLAG, ['lottery_configs', 'note text']])
        self.assertTrue(sql.startswith('BEGIN;') and sql.endswith('COMMIT;'))
        self.assertIn('lock_timeout', sql)
        self.assertIn('ADD COLUMN IF NOT EXISTS "miss_bonus_from_floor" boolean DEFAULT false NOT NULL', sql)
        self.assertIn('pg_get_expr', sql)

    def test_explicit_migrations_require_review_even_if_empty_db_would_match(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / 'model').mkdir()
            for path in ('go.mod', 'go.sum', 'model/main.go'):
                (root / path).touch()
            initial = protected_inputs(root)
            business = root / 'model/feature.go'
            business.write_text('func Odds() int { return 1 }')
            self.assertEqual(protected_inputs(root), initial)
            business.write_text('func migrateExistingRows() {}')
            self.assertNotEqual(protected_inputs(root), initial)
            business.unlink()
            (root / 'go.sum').write_text('different')
            self.assertNotEqual(protected_inputs(root), initial)

    def test_same_replay_path_for_manual_and_push(self):
        yaml = (Path(__file__).parents[2] / '.github/workflows/build-aiproxy-image.yml').read_text()
        self.assertIn('  workflow_dispatch:', yaml)
        self.assertIn('  push:\n    branches:\n      - main', yaml)
        self.assertNotIn('github.event_name', yaml)
        self.assertIn('needs: [docker, schema]', yaml)
        self.assertIn('DEPLOY_SCHEMA_PLAN: ${{ needs.schema.outputs.plan }}', yaml)
        self.assertRegex(yaml, r'envs: .*\bDEPLOY_SCHEMA_PLAN\b')


class HostChecks(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        root = Path(tmp.name)
        config = {'enabled': True, 'service': 'new-api', 'proxy_container': 'new-api-router',
                  'maintenance_container': 'new-api', 'legacy_ingress_drained': True,
                  'multi_instance_reviewed': True, 'pool_limits': {'max_open': 12, 'max_idle': 4}}
        (root / '.gapless.json').write_text(json.dumps(config))
        self.release = NewAPIRelease(root, 'new-api', 'ghcr.io/zhuguoliang1014/new-api@sha256:' + 'c' * 64,
                                     NEW, '100-1', root / 'recovery')
        self.release.previous = 'old:3000'
        self.release.old_info = {'Image': 'old-image'}
        self.old = {'org.opencontainers.image.revision': OLD, SCHEMA_LABEL: INPUTS[0]}
        self.new = {'org.opencontainers.image.revision': NEW, SCHEMA_LABEL: INPUTS[1]}
        self.plan = {'revisions': [OLD, NEW], 'inputs': INPUTS, 'columns': [FLAG]}

    def verify(self, plan):
        value = base64.b64encode(json.dumps(plan).encode()).decode()
        with patch.dict(os.environ, DEPLOY_SCHEMA_PLAN=value):
            self.release.verify_schema_change(self.old, self.new)

    def test_missing_stale_or_invalid_plan_cannot_grant_overlap(self):
        for override in ({'revisions': [NEW, NEW]}, {'revisions': [OLD, OLD]}, {'inputs': INPUTS[::-1]},
                         {'inputs': [INPUTS[0], '3' * 64]}, {'columns': [['x', 'a integer NOT NULL']]},
                         {'sql': 'untrusted'}, {'columns': [None]}):
            with self.subTest(override=override), self.assertRaises(GaplessError):
                self.verify({**self.plan, **override})
        for value in ('', 'invalid'):
            with patch.dict(os.environ, DEPLOY_SCHEMA_PLAN=value), self.assertRaises(GaplessError):
                self.release.verify_schema_change(self.old, self.new)
        self.assertIsNone(self.release.schema_plan)

    def test_initial_gate_binds_replay_to_live_images_and_preserves_existing_reviews(self):
        def lookup(kind, name):
            if name == 'new-api-router':
                return {'Image': 'proxy', 'NetworkSettings': {'Networks': {}}}
            if name == PROXY_IMAGE:
                return {'Id': 'proxy'}
            if kind == 'container':
                return {'Image': 'old-image', 'State': {'Running': True}, 'Config': {'Env': []}}
            return {'Config': {'Labels': self.old if name == 'old-image' else self.new}}

        plan = base64.b64encode(json.dumps(self.plan).encode()).decode()
        with (patch('kamal_deploy.inspect', side_effect=lookup),
              patch.object(self.release, 'targets', return_value='old:3000'),
              patch('kamal_deploy.command', side_effect=['old', '200|5'] * 3),
              patch.dict(os.environ, DEPLOY_SCHEMA_PLAN='')):
            with self.assertRaisesRegex(GaplessError, 'No verified schema plan'):
                self.release.verify_initial()
            self.release.config['schema_reviews'] = {NEW: INPUTS[1]}
            self.release.verify_initial()
            self.release.config['schema_reviews'] = {}
            self.old[SCHEMA_LABEL] = INPUTS[1]
            self.release.verify_initial()
            self.assertIsNone(self.release.schema_plan)
            self.old[SCHEMA_LABEL] = INPUTS[0]
            os.environ['DEPLOY_SCHEMA_PLAN'] = plan
            self.release.verify_initial()
            self.assertEqual(self.release.schema_plan, self.plan)

    def test_expansion_runs_after_backup_before_start_and_fails_closed(self):
        self.verify(self.plan)
        events = []
        def backup():
            self.release.recovery.mkdir()
            events.append('backup')
        with (patch.object(self.release, 'verify_initial'), patch.object(self.release, 'guard'),
              patch.object(self.release, 'targets', return_value='old:3000'),
              patch('deploy_new_api.inspect', return_value=self.release.old_info),
              patch('deploy_new_api.subprocess.run') as execute, patch.object(self.release, 'create') as start):
            execute.return_value.returncode = 1
            with self.assertRaisesRegex(GaplessError, 'expansion failed'):
                self.release.deploy(backup)
            self.assertEqual(events, ['backup'])
            self.assertEqual(execute.call_args.kwargs['input'], expansion_sql([FLAG]))
            start.assert_not_called()
            self.assertEqual(json.loads((self.release.recovery / 'schema-plan.json').read_text()), self.plan)

    def test_no_ddl_for_logic_changes_and_no_writes_on_drift(self):
        self.release.recovery.mkdir()
        with (patch.object(self.release, 'targets', return_value='old:3000') as targets,
              patch('deploy_new_api.inspect', return_value=self.release.old_info),
              patch('deploy_new_api.subprocess.run') as execute):
            self.verify({**self.plan, 'columns': []})
            self.release.prepare_schema()
            self.verify(self.plan)
            targets.return_value = 'other:3000'
            with self.assertRaisesRegex(GaplessError, 'changed'):
                self.release.prepare_schema()
            execute.assert_not_called()
