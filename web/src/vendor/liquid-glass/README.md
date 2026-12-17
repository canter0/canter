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

The onboarding transition and menus use the same registry's
[slide](https://liquidglass.onemorethink.dev/r/slide-to-confirm.json),
[sweep](https://liquidglass.onemorethink.dev/r/sweep.json) and
[popup](https://liquidglass.onemorethink.dev/r/select.json) sources.
Keep the embedded Distortion Waves notices. The slide syncs its gesture
options in a layout effect and retains its outgoing status in React state.
The popup and sweep have minor lint-only edits. The Canter adapters own
dismissal, focus, application state and the non-animated path.

Canter buttons start pulling at the initial press even on wide controls.
Button highlights are capped to keep white labels legible while held.
The shared control handler uses the same spring and resistance functions for
plain buttons and when WebGL is unavailable.
