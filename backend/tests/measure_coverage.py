"""Line coverage of backend/app using only the standard library.

coverage.py / pytest-cov are not installed here, so this runs the pytest suite
in-process under ``sys.settrace`` (plus ``threading.settrace``: FastAPI runs
sync endpoints and ``yield`` dependencies in worker threads) and compares the
lines that ran with each ``app/**/*.py`` file's executable lines. Executable
lines come from the compiled bytecode's line table (``dis.findlinestarts``),
which is the same table the tracer's ``line`` events are raised from, so the
two sets are directly comparable. Tracing starts before pytest imports
anything, so import-time (module-level) lines count too.

Usage, from the repo root or anywhere:

    python backend/tests/measure_coverage.py          # whole suite
    python backend/tests/measure_coverage.py -k rag   # extra args go to pytest

Prints a per-file table with the missing line numbers. Exit status is pytest's.
"""
import ast
import dis
import os
import sys
import threading
import types

TESTS_DIR = os.path.dirname(os.path.abspath(__file__))
BACKEND_DIR = os.path.dirname(TESTS_DIR)
APP_DIR = os.path.join(BACKEND_DIR, "app")
_APP_PREFIX = os.path.normcase(APP_DIR) + os.sep

sys.path.insert(0, BACKEND_DIR)
from tests._py39_compat import COMPILE_FLAGS  # noqa: E402

_executed = {}  # normalised filename -> set of line numbers that ran
_is_app = {}  # co_filename -> normalised filename, or None if outside app/


def _key(filename):
    if filename not in _is_app:
        norm = os.path.normcase(os.path.abspath(filename))
        _is_app[filename] = norm if norm.startswith(_APP_PREFIX) else None
    return _is_app[filename]


def _local_trace(frame, event, arg):
    if event == "line":
        _executed.setdefault(_key(frame.f_code.co_filename), set()).add(frame.f_lineno)
    return _local_trace


def _global_trace(frame, event, arg):
    return _local_trace if _key(frame.f_code.co_filename) else None


def executable_lines(path):
    with open(path, encoding="utf-8") as fh:
        source = fh.read()
    if not ast.parse(source).body:
        return set()  # an empty __init__.py has nothing to run
    lines, stack = set(), [compile(source, path, "exec", flags=COMPILE_FLAGS, dont_inherit=True)]
    while stack:
        code = stack.pop()
        lines.update(line for _, line in dis.findlinestarts(code) if line)
        stack.extend(c for c in code.co_consts if isinstance(c, types.CodeType))
    return lines


def _ranges(numbers):
    out, nums = [], sorted(numbers)
    for i, n in enumerate(nums):
        if i and n == nums[i - 1] + 1:
            out[-1][1] = n
        else:
            out.append([n, n])
    return ", ".join(str(a) if a == b else f"{a}-{b}" for a, b in out)


def report():
    rows, total_stmts, total_miss = [], 0, 0
    for root, _dirs, files in os.walk(APP_DIR):
        if "__pycache__" in root:
            continue
        for name in sorted(files):
            if not name.endswith(".py"):
                continue
            path = os.path.join(root, name)
            stmts = executable_lines(path)
            missing = stmts - _executed.get(os.path.normcase(os.path.abspath(path)), set())
            rows.append((os.path.relpath(path, BACKEND_DIR).replace(os.sep, "/"), stmts, missing))
            total_stmts += len(stmts)
            total_miss += len(missing)

    def pct(stmts, miss):
        return 100.0 if not stmts else 100.0 * (stmts - miss) / stmts

    width = max(len(r[0]) for r in rows + [("TOTAL", 0, 0)])
    print(f"\n{'File':<{width}}  Stmts   Miss   Cover   Missing")
    print("-" * (width + 40))
    for rel, stmts, missing in sorted(rows):
        cover = pct(len(stmts), len(missing))
        print(f"{rel:<{width}}  {len(stmts):5}  {len(missing):5}  {cover:5.1f}%   {_ranges(missing)}")
    print("-" * (width + 40))
    print(f"{'TOTAL':<{width}}  {total_stmts:5}  {total_miss:5}  {pct(total_stmts, total_miss):5.1f}%")


def main(argv):
    import pytest

    threading.settrace(_global_trace)
    sys.settrace(_global_trace)
    try:
        status = pytest.main([os.path.join(TESTS_DIR), "-q", "-p", "no:cacheprovider", *argv])
    finally:
        sys.settrace(None)
        threading.settrace(None)
    report()
    return int(status)


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
