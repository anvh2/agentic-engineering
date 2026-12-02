import pathlib
import tempfile
import unittest
from benchmark import prepare, WORKLOADS


class BenchmarkTest(unittest.TestCase):
    def test_baselines_and_inputs_are_reproducible(self):
        with tempfile.TemporaryDirectory() as directory:
            for workload in WORKLOADS:
                a = prepare(pathlib.Path(directory) / (workload + "a"), workload, "sonnet", "gpt-6-sol")
                b = prepare(pathlib.Path(directory) / (workload + "b"), workload, "sonnet", "gpt-6-sol")
                self.assertEqual(a, b)
                self.assertFalse(a["nativeAuthorized"])


if __name__ == "__main__":
    unittest.main()
