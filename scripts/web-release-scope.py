"""Print 'web' only for a known ancestor and presentation-source changes."""
import re
import subprocess
import sys


def scope(base, head):
    if not all(re.fullmatch('[0-9a-f]{40}', ref) for ref in (base, head)):
        return 'full'
    if subprocess.run(['git', 'merge-base', '--is-ancestor', base, head]).returncode:
        return 'full'
    diff = subprocess.check_output(['git', 'diff', '--name-only', '--no-renames', '-z', base, head])
    files = diff.rstrip(b'\0').split(b'\0')
    allowed = rb'web/src/(?:components/[\w./-]+\.(?:tsx|module\.css)|app/globals\.css)'
    return 'web' if all(re.fullmatch(allowed, name) for name in files) else 'full'


if __name__ == '__main__':
    print(scope(*sys.argv[1:]))
