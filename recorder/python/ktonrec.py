"""ktonrec for Python: command boundaries for the kton recorder in an IPython kernel
(Positron's Python console, Jupyter).

The shim (libktontrace.so) sees every file a process touches; it does not know where one
console command ends and the next begins. As r/ktonrec does for R, this writes those
boundaries into the same log:

  ENV   once: the interpreter's own directories, so the watcher counts them as environment,
        the working directory as the project, and lang=python
  TASK  after every execution (IPython post_run_cell), status ok|err, with the code
  DERIVE  a pharmpy modeling call that took or gave a model (ktonpharmpy)
  END   when the kernel exits

Loaded by the IPython startup file `cockpit recorder install` places (50-kton.py), and only when the
process runs under the shim. Which file the code came from comes from the Positron extension.
"""
import atexit
import os
import site
import sys
import time

_state = {}


def _esc(s):
    # the shim's v2 escaping, so a line stays a line and the path stays the path
    return s.replace("\\", "\\\\").replace("\t", "\\t").replace("\n", "\\n").replace("\r", "\\r")


def _paused():
    return os.path.exists(os.path.join(os.path.dirname(_state["log"]), "PAUSED"))


def _line(op, mode="-", path="-", extra="-"):
    if op not in ("ENV", "END") and _paused():
        if op != "TASK":
            return
        # still a boundary, so what the shim logged before it saw PAUSED is dropped, not
        # handed to the next command; the code itself is not written
        mode, extra = "paused", "-"
    line = "%d\t%d\t0\t%s\t%s\t%s\t0\t0\t0\t%s\n" % (
        time.time_ns(), os.getpid(), op, mode, _esc(path) or "-", _esc(extra) or "-")
    try:
        fd = os.open(_state["log"], os.O_WRONLY | os.O_APPEND)  # one write per line, as the shim
        try:
            os.write(fd, line.encode("utf-8", "replace"))
        finally:
            os.close(fd)
    except OSError:  # the log is gone (cleaned up, a moved directory): recording must not disturb
        pass


def _env_dirs():
    dirs = {sys.prefix, sys.base_prefix, sys.exec_prefix, os.path.dirname(os.path.abspath(__file__))}
    try:
        dirs.update(site.getsitepackages())
        dirs.add(site.getusersitepackages())
    except AttributeError:  # a virtualenv's old site module
        pass
    for mod in ("IPython", "ipykernel", "positron"):  # the kernel's own files
        m = sys.modules.get(mod)
        if m is not None and getattr(m, "__file__", None):
            dirs.add(os.path.dirname(os.path.dirname(m.__file__)))
    return sorted(d for d in dirs if d)


def _post_run_cell(result):
    _state["n"] += 1
    info = getattr(result, "info", None)
    code = getattr(info, "raw_cell", "") or ""
    _line("TASK", "ok" if getattr(result, "success", True) else "err", str(_state["n"]), code[:300])


class _PharmpyHook:
    """Wraps pharmpy.modeling the moment it is imported (ktonpharmpy), so even
    `from pharmpy.modeling import *` in the importing cell gets the recorded functions."""

    def find_spec(self, name, path=None, target=None):
        if name != "pharmpy.modeling":
            return None
        import importlib.machinery
        import importlib.util

        sys.meta_path.remove(self)  # find the real module, once
        try:
            spec = importlib.util.find_spec(name)
        finally:
            sys.meta_path.insert(0, self)
        if spec is None or spec.loader is None:
            return spec
        loader = spec.loader

        class _Loader:
            def create_module(self, spec):
                return loader.create_module(spec) if hasattr(loader, "create_module") else None

            def exec_module(self, module):
                loader.exec_module(module)
                try:
                    _state["kp"].wrap_modeling(module, _line)
                except Exception as e:  # recording must never break the console
                    print("kton: pharmpy calls not recorded:", e, file=sys.stderr)

        spec.loader = _Loader()
        return spec


def _watch_pharmpy():
    # imported now, while 50-kton.py has the recorder's folder on sys.path (it is removed after start)
    import ktonpharmpy

    _state["kp"] = ktonpharmpy
    m = sys.modules.get("pharmpy.modeling")
    if m is not None:  # imported before the recorder started
        try:
            ktonpharmpy.wrap_modeling(m, _line)
        except Exception:
            pass
        return
    if not any(isinstance(f, _PharmpyHook) for f in sys.meta_path):
        sys.meta_path.insert(0, _PharmpyHook())


def start(ip):
    """Start writing boundaries for the IPython shell ip. Does nothing without a log."""
    log = os.environ.get("KTON_TRACE_LOG", "")
    if not log or "%p" in log or ip is None or _state.get("on"):
        return False
    _state.update(log=log, n=0, on=True)
    _line("ENV", "-", ",".join(_env_dirs()), "project=%s;lang=python" % os.getcwd())
    ip.events.register("post_run_cell", _post_run_cell)
    _watch_pharmpy()  # pharmpy's model derivations as DERIVE lines (ktonpharmpy)
    atexit.register(lambda: _line("END"))
    return True
