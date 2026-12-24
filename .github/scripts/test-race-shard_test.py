"""Exercise the CI entry point with a recorded Go command boundary.

Case table: each shard x test/example/fuzz; discovery/test failures; invalid
indices; empty discovery/selection; the weighted plan of game tests and other
packages (heavy ones apart, unknown ones at the mean, weights parsed from race
logs).
Invariant: every test and every other package runs exactly once with race
detection and a timeout.
Persistence: N/A. No game code or fixtures are changed.
"""

import json
import os
from pathlib import Path
import re
import subprocess
import tempfile
import unittest


SCRIPT = Path(__file__).with_name("test-race-shard.sh").resolve()
PLANNER = Path(__file__).with_name("race-shard-plan.py").resolve()
NAMES = ["TestA", "TestAB", "TestC", "TestD", "ExampleRun", "FuzzParse", "TestE"]
PACKAGES = ["example/game", "example/game/internal/game", "example/game/internal/config"]
OTHERS = [PACKAGES[0], PACKAGES[2]]


class RaceShardTest(unittest.TestCase):
    def run_shard(self, index, count=4, names=NAMES, fail="", weights=None):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            weights_file = root / "weights.txt"
            weights_file.write_text("".join(f"{n} {w}\n" for n, w in (weights or {}).items()))
            fake_go = root / "go"
            fake_go.write_text("""#!/usr/bin/env python3
import json, os, sys
args = sys.argv[1:]
with open(os.environ['COMMAND_LOG'], 'a') as log:
    log.write(json.dumps(args) + '\\n')
kind = ('discover' if '-list' in args else
        'packages' if args == ['list', './...'] else
        'import' if args[0] == 'list' else
        'test' if './internal/game' in args else 'other')
if kind == os.environ['FAIL_COMMAND']:
    sys.exit(7)
if kind == 'discover':
    print('\\n'.join(json.loads(os.environ['TEST_NAMES'])))
    print('ok  example/game/internal/game 0.001s')
elif kind == 'packages':
    print('\\n'.join(json.loads(os.environ['PACKAGES'])))
elif kind == 'import':
    print('example/game/internal/game')
""")
            fake_go.chmod(0o755)
            log = root / "commands.jsonl"
            env = dict(os.environ, PATH=str(root) + os.pathsep + os.environ["PATH"],
                       COMMAND_LOG=str(log), FAIL_COMMAND=fail,
                       TEST_NAMES=json.dumps(names), PACKAGES=json.dumps(PACKAGES),
                       RACE_TEST_WEIGHTS=str(weights_file))
            result = subprocess.run(["bash", str(SCRIPT), str(index), str(count)],
                                    env=env, capture_output=True, text=True)
            commands = [json.loads(line) for line in log.read_text().splitlines()] if log.exists() else []
            return result, commands

    def shard_of(self, weights, count=4):
        """The shard that runs each test and each other package."""
        owner = {}
        for index in range(count):
            result, commands = self.run_shard(index, count, weights=weights)
            self.assertEqual(result.returncode, 0, result.stderr)
            runs = [c for c in commands if c[0] == "test" and "-list" not in c]
            self.assertTrue(runs)
            for command in runs:
                self.assertIn("-race", command)
                self.assertIn("-count=1", command)
                self.assertEqual(command[command.index("-timeout") + 1], "15m")
                if "-run" in command:
                    pattern = command[command.index("-run") + 1]
                    self.assertFalse(re.search(pattern, "TestABExtra"))
                    self.assertEqual(command[-1], "./internal/game")
                    ran = [name for name in NAMES if re.search(pattern, name)]
                else:
                    ran = command[command.index("15m") + 1:]
                self.assertTrue(ran)
                for name in ran:
                    self.assertNotIn(name, owner)
                    owner[name] = index
        self.assertCountEqual(owner, NAMES + OTHERS)
        return owner

    def test_partition_covers_each_parent_and_other_package_once(self):
        self.shard_of({})

    def test_heavy_tests_go_to_separate_shards(self):
        heavy = {"TestA": 300, "TestC": 290, "TestD": 280, "TestE": 270}
        light = {"TestAB": 1, "ExampleRun": 1, "FuzzParse": 1, "pkg:" + OTHERS[0]: 1, "pkg:" + OTHERS[1]: 1}
        owner = self.shard_of(heavy | light)
        self.assertEqual(sorted(owner[n] for n in heavy), [0, 1, 2, 3])
        # The light ones fill the least loaded shard, never doubling a heavy one.
        self.assertEqual({owner[n.removeprefix("pkg:")] for n in light}, {3})

    def test_a_heavy_package_can_hold_a_shard_alone(self):
        owner = self.shard_of({n: 1 for n in NAMES} | {"pkg:" + OTHERS[0]: 1, "pkg:" + OTHERS[1]: 300}, count=2)
        self.assertEqual([n for n, shard in owner.items() if shard == owner[OTHERS[1]]], [OTHERS[1]])

    def test_plan_is_stable(self):
        weights = {"TestA": 5, "TestC": 50}
        self.assertEqual(self.shard_of(weights), self.shard_of(weights))

    def test_unknown_tests_weigh_the_mean(self):
        # The five unknown tests and two unknown packages weigh the mean, 100:
        # TestA's shard takes three of them, the other shard four plus TestC.
        owner = self.shard_of({"TestA": 190, "TestC": 10}, count=2)
        self.assertNotEqual(owner["TestA"], owner["TestC"])
        under_a = [n for n in owner if owner[n] == owner["TestA"]]
        self.assertEqual(len(under_a), 4)

    def test_weights_from_logs_keep_top_level_tests_and_other_packages(self):
        with tempfile.TemporaryDirectory() as directory:
            game, others = Path(directory) / "game.log", Path(directory) / "others.log"
            game.write_text("--- PASS: TestA (12.50s)\n    --- PASS: TestA/sub (3.00s)\n"
                            "--- FAIL: TestB (0.01s)\nok  \texample/internal/game\t13.0s\n")
            others.write_text("ok  \texample/config\t38.5s\n?   \texample/tool\t[no test files]\n")
            result = subprocess.run(["python3", str(PLANNER), "--weights-from-logs", str(game), str(others)],
                                    capture_output=True, text=True)
            self.assertEqual(result.returncode, 0, result.stderr)
            lines = [l for l in result.stdout.splitlines() if not l.startswith("#")]
            self.assertEqual(lines, ["TestA 12.50", "TestB 0.01", "pkg:example/config 38.50"])

    def test_failures_propagate(self):
        for failure, command_count in [("discover", 1), ("import", 2), ("packages", 3),
                                       ("test", 4), ("other", 5)]:
            with self.subTest(failure=failure):
                result, commands = self.run_shard(0, count=1, fail=failure)
                self.assertEqual(result.returncode, 7, result.stderr)
                self.assertEqual(len(commands), command_count)

    def test_invalid_indices_never_invoke_go(self):
        for index, count in [(-1, 4), (4, 4), (0, 0), ("x", 4), (0, "x"), ("01", 4)]:
            with self.subTest(index=index, count=count):
                result, commands = self.run_shard(index, count)
                self.assertEqual(result.returncode, 2)
                self.assertEqual(commands, [])

    def test_empty_selection_cannot_run_all_tests(self):
        for index, names in [(0, []), (3, ["TestOnly"])]:
            with self.subTest(index=index, names=names):
                result, commands = self.run_shard(index, names=names)
                self.assertEqual(result.returncode, 1)
                self.assertFalse([c for c in commands if c[0] == "test" and "-list" not in c])


if __name__ == "__main__":
    unittest.main()
