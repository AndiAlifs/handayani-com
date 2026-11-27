"""Lets the test suite import ``app`` on Python 3.9.

The service targets Python 3.10+ (the Dockerfile runs 3.12), and ``app/ai.py`` /
``app/wa_ai.py`` use ``AIConfig | None`` in function signatures, which 3.9
evaluates at definition time and rejects with a TypeError. This module does NOT
change the app: on 3.9 only, it installs an import hook that compiles the
``app`` package's own source files with ``from __future__ import annotations``
switched on, so annotations stay unevaluated strings (FastAPI and pydantic
resolve those themselves). Line numbers are untouched, so coverage still maps.

On 3.10+ ``install()`` does nothing and the app is imported exactly as in
production.
"""
import __future__
import importlib.abc
import importlib.machinery
import os
import sys

APP_DIR = os.path.normcase(
    os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "app")
)

NEEDS_SHIM = sys.version_info < (3, 10)

# Flags used to compile app source. The coverage measurer compiles with the same
# flags so its executable-line table matches the code that actually ran.
COMPILE_FLAGS = __future__.annotations.compiler_flag if NEEDS_SHIM else 0


def _in_app(path: str) -> bool:
    return os.path.normcase(os.path.abspath(path)).startswith(APP_DIR + os.sep)


class _PostponedAnnotationsLoader(importlib.machinery.SourceFileLoader):
    def get_code(self, fullname):
        # Always compile from source: a cached .pyc built without the flag
        # would bring the TypeError straight back.
        path = self.get_filename(fullname)
        return compile(self.get_data(path), path, "exec", flags=COMPILE_FLAGS, dont_inherit=True)


class _AppFinder(importlib.abc.MetaPathFinder):
    def find_spec(self, fullname, path, target=None):
        if fullname != "app" and not fullname.startswith("app."):
            return None
        spec = importlib.machinery.PathFinder.find_spec(fullname, path)
        if spec is None or not (spec.origin or "").endswith(".py") or not _in_app(spec.origin):
            return spec
        spec.loader = _PostponedAnnotationsLoader(fullname, spec.origin)
        return spec


def install() -> None:
    if NEEDS_SHIM and not any(isinstance(f, _AppFinder) for f in sys.meta_path):
        sys.meta_path.insert(0, _AppFinder())
