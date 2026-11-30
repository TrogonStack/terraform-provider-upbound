import ast
from pathlib import Path
import re
import unittest


WORKFLOW = Path(__file__).resolve().parents[2] / ".github/workflows/release.yaml"


def job_block(source, name):
    block = re.search(r"^  " + re.escape(name) + r":\n(.*?)(?=^  [a-zA-Z0-9_-]+:\n|\Z)", source.split("jobs:\n", 1)[1], re.M | re.S)
    if block is None:
        raise AssertionError("Missing workflow job: " + name)
    return block.group(1)


def evaluate_guard(expression, values):
    tree = ast.parse(expression.replace("&&", " and ").replace("||", " or "), mode="eval")

    def evaluate(node):
        if isinstance(node, ast.Constant):
            return node.value
        if isinstance(node, ast.Attribute):
            parts = []
            while isinstance(node, ast.Attribute):
                parts.append(node.attr)
                node = node.value
            if not isinstance(node, ast.Name):
                raise AssertionError("Unsupported workflow context")
            parts.append(node.id)
            return values[".".join(reversed(parts))]
        if isinstance(node, ast.BoolOp):
            results = (bool(evaluate(value)) for value in node.values)
            if isinstance(node.op, ast.And):
                return all(results)
            if isinstance(node.op, ast.Or):
                return any(results)
        if isinstance(node, ast.Compare) and len(node.ops) == 1 and isinstance(node.ops[0], ast.Eq):
            left, right = evaluate(node.left), evaluate(node.comparators[0])
            if isinstance(left, str) and isinstance(right, str):
                return left.casefold() == right.casefold()
            return left == right
        if isinstance(node, ast.Call) and isinstance(node.func, ast.Name) and node.func.id == "format" and not node.keywords:
            arguments = [evaluate(argument) for argument in node.args]
            return arguments[0].format(*arguments[1:])
        raise AssertionError("Unsupported operator in workflow guard")

    return bool(evaluate(tree.body))


class ReleaseWorkflowGuardsTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.source = WORKFLOW.read_text()
        cls.jobs = {name: job_block(cls.source, name) for name in ("release-please", "goreleaser", "verify-releaser", "verify-signing")}
        cls.guards = {name: re.search(r"^    if: (.+)$", body, re.M).group(1) for name, body in cls.jobs.items()}
        cls.default_mode = re.search(r"^        default: (\w+)$", cls.source, re.M).group(1)

    def test_dispatch_defaults_to_verification(self):
        self.assertEqual(self.default_mode, "verify")
        self.assertIn("options: [verify, release]", self.source)

    def test_event_mode_enablement_and_branch_matrix(self):
        cases = [
            ("disabled push", "push", "", "false", "refs/heads/main", (False, False, False)),
            ("enabled push", "push", "", "true", "refs/heads/main", (True, False, False)),
            ("default verification", "workflow_dispatch", None, "false", "refs/heads/main", (False, True, True)),
            ("enabled default verification", "workflow_dispatch", None, "true", "refs/heads/main", (False, True, True)),
            ("explicit verification", "workflow_dispatch", "verify", "false", "refs/heads/main", (False, True, True)),
            ("disabled explicit release", "workflow_dispatch", "release", "false", "refs/heads/main", (False, False, False)),
            ("enabled explicit release", "workflow_dispatch", "release", "true", "refs/heads/main", (True, False, False)),
            ("feature verification", "workflow_dispatch", "verify", "true", "refs/heads/feature", (False, False, False)),
            ("feature release", "workflow_dispatch", "release", "true", "refs/heads/feature", (False, False, False)),
            ("tag release", "push", "release", "true", "refs/tags/v0.1.0", (False, False, False)),
            ("pull request", "pull_request", "release", "true", "refs/heads/main", (False, False, False)),
            ("pull request target", "pull_request_target", "release", "true", "refs/heads/main", (False, False, False)),
            ("unknown manual mode", "workflow_dispatch", "other", "true", "refs/heads/main", (False, False, False)),
            ("repository dispatch", "repository_dispatch", "release", "true", "refs/heads/main", (False, False, False)),
        ]
        for name, event, mode, enabled, ref, expected in cases:
            with self.subTest(name=name):
                values = {
                    "github.event_name": event,
                    "github.ref": ref,
                    "github.event.repository.default_branch": "main",
                    "inputs.mode": self.default_mode if mode is None else mode,
                    "vars.RELEASE_AUTOMATION_ENABLED": enabled,
                }
                actual = tuple(evaluate_guard(self.guards[job], values) for job in ("release-please", "verify-releaser", "verify-signing"))
                self.assertEqual(actual, expected)

    def test_verification_jobs_cannot_publish(self):
        for name, environment in (("verify-releaser", "github-app-releaser"), ("verify-signing", "release-signing")):
            with self.subTest(job=name):
                body = self.jobs[name]
                self.assertIn("    environment: " + environment, body)
                self.assertRegex(body, r"(?m)^      contents: read$")
                self.assertNotRegex(body, r"(?m)^      contents: write$")
                self.assertNotIn("    needs:", body)
                self.assertNotRegex(body, r"release-please@|mise run release|goreleaser release|gh release|git push|git tag|upload-artifact|upload-release")
        self.assertIn("    needs: release-please", self.jobs["goreleaser"])
        self.assertEqual(self.guards["goreleaser"], "needs.release-please.outputs.releases_created == 'true'")
        self.assertEqual(self.source.count("TrogonStack/github-actions/actions/release-please@"), 1)


if __name__ == "__main__":
    unittest.main()
