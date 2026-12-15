# Liquid Glass UI

These are the shared renderer files from the
[Liquid Glass UI component registry](https://liquidglass.onemorethink.dev/r/card.json).
The MIT license is reproduced in LICENSE. The React adapter and Canter-specific
optics live in `src/components/workspace-glass.tsx`.

Local changes keep regular expressions compatible with ES2017, use constant position
coordinates, and synchronize render parameters in a layout effect after React commits.

To update, extract only `glass-layer.tsx`, `engine.ts`, and `dom-snapshot.ts`
from the registry, review the changes, and check both WebGL2 and CSS fallback
rendering in the dashboard.
