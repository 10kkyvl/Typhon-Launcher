import type { Events } from '@wailsio/runtime';

export const Types = {
  Common: {
    WindowDPIChanged: 'common:WindowDPIChanged',
    WindowMaximise: 'common:WindowMaximise',
    WindowUnMaximise: 'common:WindowUnMaximise',
    WindowRestore: 'common:WindowRestore',
    WindowFullscreen: 'common:WindowFullscreen',
    WindowUnFullscreen: 'common:WindowUnFullscreen',
  },
  Windows: {
    WindowDidMove: 'windows:WindowDidMove',
    WindowMaximise: 'windows:WindowMaximise',
    WindowUnMaximise: 'windows:WindowUnMaximise',
    WindowRestore: 'windows:WindowRestore',
    WindowFullscreen: 'windows:WindowFullscreen',
    WindowUnFullscreen: 'windows:WindowUnFullscreen',
  },
  Mac: {
    WindowDidChangeScreen: 'mac:WindowDidChangeScreen',
    WindowMaximise: 'mac:WindowMaximise',
    WindowUnMaximise: 'mac:WindowUnMaximise',
    WindowDidEnterFullScreen: 'mac:WindowDidEnterFullScreen',
    WindowDidExitFullScreen: 'mac:WindowDidExitFullScreen',
  },
} satisfies { [P in keyof typeof Events.Types]?: Partial<(typeof Events.Types)[P]> };
