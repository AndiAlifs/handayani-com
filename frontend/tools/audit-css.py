"""Find CSS classes used in component templates that no reachable stylesheet defines.

Angular's per-component style encapsulation means a class defined in ANOTHER
component's .css is invisible here. So for each template the reachable set is
exactly: its own component .css + global styles.css. Anything else silently
renders unstyled — which is the bug class this audit exists to catch.
"""
import io
import os
import re
import sys

ROOT = 'src/app'
GLOBAL_CSS_PATH = 'src/styles.css'


def defined_classes(css: str) -> set:
    css = re.sub(r'/\*.*?\*/', '', css, flags=re.S)
    return set(re.findall(r'\.(-?[_a-zA-Z][_a-zA-Z0-9-]*)', css))


def read(path: str) -> str:
    return io.open(path, encoding='utf-8').read()


# Angular adds these itself; never flag them.
IGNORE = {
    'ng-star-inserted', 'ng-untouched', 'ng-pristine', 'ng-valid', 'ng-invalid',
    'ng-dirty', 'ng-touched', 'ng-submitted', 'ng-pending',
}


def used_classes(html: str) -> set:
    out = set()
    for m in re.finditer(r'\bclass\s*=\s*"([^"]*)"', html):
        for tok in m.group(1).split():
            if '{' in tok or '}' in tok or tok.startswith('['):
                continue
            out.add(tok)
    for m in re.finditer(r'\[class\.([_a-zA-Z][_a-zA-Z0-9-]*)\]', html):
        out.add(m.group(1))
    for m in re.finditer(r'\[ngClass\]\s*=\s*"\'([^\']+)\'"', html):
        out.update(m.group(1).split())
    return out - IGNORE


def main() -> int:
    global_defined = defined_classes(read(GLOBAL_CSS_PATH))

    # Where else each unreachable class IS defined, so the report says whether
    # it is a typo or a cross-component leak.
    elsewhere = {}
    for dirpath, _, files in os.walk(ROOT):
        for f in files:
            if f.endswith('.css'):
                p = os.path.join(dirpath, f)
                for c in defined_classes(read(p)):
                    elsewhere.setdefault(c, []).append(p.replace(os.sep, '/'))

    rows = []
    for dirpath, _, files in os.walk(ROOT):
        for f in files:
            if not f.endswith('.component.html'):
                continue
            html_path = os.path.join(dirpath, f)
            css_path = html_path[:-5] + '.css'
            own = defined_classes(read(css_path)) if os.path.exists(css_path) else set()
            used = used_classes(read(html_path))
            missing = sorted(c for c in used if c not in own and c not in global_defined)
            if missing:
                rows.append((html_path.replace(os.sep, '/'), len(used), missing))

    rows.sort(key=lambda r: -len(r[2]))
    total = sum(len(r[2]) for r in rows)
    print('templates with unreachable classes: %d    total unreachable: %d\n' % (len(rows), total))

    for path, nused, missing in rows:
        print('%s  (%d used, %d unreachable)' % (path, nused, len(missing)))
        for c in missing:
            other = [p for p in elsewhere.get(c, []) if not p.endswith(os.path.basename(path)[:-5] + '.css')]
            hint = ''
            if other:
                hint = '   <- defined only in %s' % ', '.join(sorted(set(other))[:2])
            print('    .%s%s' % (c, hint))
        print()

    return 1 if rows else 0


if __name__ == '__main__':
    sys.exit(main())
