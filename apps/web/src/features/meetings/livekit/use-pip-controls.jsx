import { useCallback, useEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { Mic, MicOff, MonitorOff, MonitorUp, Video, VideoOff } from 'lucide-react';

const PIP_STYLES = `
  *, *::before, *::after { box-sizing: border-box; margin: 0; padding: 0; }
  html, body {
    width: 100%;
    height: 100%;
    overflow: hidden;
    font-family: "Zen Kaku Gothic New", -apple-system, BlinkMacSystemFont, "Segoe UI", Helvetica, Arial, sans-serif;
    -webkit-font-smoothing: antialiased;
  }
  html[data-theme="light"] {
    --bg: #F3EEE4;
    --s1: #EAE3D6;
    --s2: #E0D8C8;
    --ink: #1A1715;
    --ink2: #524B43;
    --rule: #CFC6B5;
    --rule-strong: #8A8276;
    --red: #E80C0C;
    --red-hover: #D9161C;
    --red-text: #C10909;
  }
  html[data-theme="dark"] {
    --bg: #141311;
    --s1: #1D1B18;
    --s2: #272420;
    --ink: #EFE9DE;
    --ink2: #B5ADA0;
    --rule: #2C2825;
    --rule-strong: #6E675D;
    --red: #E80C0C;
    --red-hover: #D9161C;
    --red-text: #FF4545;
  }
  body {
    background: var(--bg);
    color: var(--ink);
    display: flex;
    align-items: center;
    justify-content: center;
  }
  .pill {
    width: 100%;
    height: 100%;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    padding: 0 14px;
  }
  .brand {
    display: flex;
    align-items: baseline;
    gap: 5px;
    font-family: Georgia, "Times New Roman", serif;
    font-size: 16px;
    font-weight: 600;
    letter-spacing: -0.02em;
    color: var(--ink);
    white-space: nowrap;
    user-select: none;
  }
  .kanji {
    color: var(--red);
    font-size: 14px;
  }
  .actions {
    display: flex;
    align-items: center;
    gap: 6px;
  }
  button {
    width: 36px;
    height: 36px;
    border: 1px solid var(--rule);
    border-radius: 0;
    background: var(--s1);
    color: var(--ink);
    display: inline-flex;
    align-items: center;
    justify-content: center;
    cursor: pointer;
    transition: background-color 140ms ease, color 140ms ease, border-color 140ms ease, transform 120ms cubic-bezier(0.23, 1, 0.32, 1);
  }
  button:hover:not(:disabled) {
    background: var(--s2);
    border-color: var(--rule-strong);
  }
  button:active:not(:disabled) {
    transform: scale(0.96);
  }
  button:disabled {
    opacity: 0.45;
    cursor: not-allowed;
  }
  button.muted {
    background: color-mix(in srgb, var(--red) 14%, var(--s1));
    color: var(--red-text);
    border-color: color-mix(in srgb, var(--red) 40%, var(--rule));
  }
  button.muted:hover:not(:disabled) {
    background: color-mix(in srgb, var(--red) 22%, var(--s1));
  }
  button.active-share {
    background: color-mix(in srgb, var(--red) 14%, var(--s1));
    color: var(--red-text);
    border-color: color-mix(in srgb, var(--red) 40%, var(--rule));
  }
  button.active-share:hover:not(:disabled) {
    background: color-mix(in srgb, var(--red) 22%, var(--s1));
  }
`;

export function isDocumentPipSupported() {
  return (
    typeof window !== 'undefined' &&
    'documentPictureInPicture' in window &&
    typeof window.documentPictureInPicture?.requestWindow === 'function'
  );
}

/**
 * Manages a Chromium Document Picture-in-Picture floating controls pill.
 * Supports manual pop-out and Chromium's automatic tab-switch PiP via MediaSession.
 */
export function usePipControls({
  isMicrophoneEnabled,
  isCameraEnabled,
  isScreenShareEnabled,
  showScreenShare,
  pendingToggle,
  onToggleMic,
  onToggleCam,
  onToggleScreenShare,
}) {
  const [pipWindow, setPipWindow] = useState(null);
  const autoOpenedRef = useRef(false);
  const supported = isDocumentPipSupported();

  const closePip = useCallback(() => {
    autoOpenedRef.current = false;
    setPipWindow((current) => {
      if (current && !current.closed) {
        try {
          current.close();
        } catch {
          // ignore close errors
        }
      }
      return null;
    });
  }, []);

  const openPip = useCallback(
    async ({ auto = false } = {}) => {
      if (!supported) return;
      if (pipWindow && !pipWindow.closed) {
        pipWindow.focus();
        return;
      }

      try {
        const win = await window.documentPictureInPicture.requestWindow({
          width: showScreenShare ? 248 : 206,
          height: 60,
        });

        const theme =
          document.documentElement.getAttribute('data-theme') || 'dark';
        win.document.documentElement.setAttribute('data-theme', theme);
        win.document.title = 'Kizuna';

        const style = win.document.createElement('style');
        style.textContent = PIP_STYLES;
        win.document.head.appendChild(style);

        win.addEventListener('pagehide', () => {
          autoOpenedRef.current = false;
          setPipWindow(null);
        });

        autoOpenedRef.current = auto;
        setPipWindow(win);
      } catch {
        // User gesture missing or browser declined PiP request
      }
    },
    [supported, pipWindow, showScreenShare]
  );

  // Sync theme changes from main window into active PiP window.
  useEffect(() => {
    if (!pipWindow || pipWindow.closed) return undefined;
    const syncTheme = () => {
      const theme =
        document.documentElement.getAttribute('data-theme') || 'dark';
      pipWindow.document.documentElement.setAttribute('data-theme', theme);
    };
    const observer = new MutationObserver(syncTheme);
    observer.observe(document.documentElement, {
      attributes: true,
      attributeFilter: ['data-theme'],
    });
    return () => observer.disconnect();
  }, [pipWindow]);

  // Register Chromium auto-PiP when switching tabs while in an active call.
  useEffect(() => {
    if (!supported || typeof navigator === 'undefined' || !navigator.mediaSession) {
      return undefined;
    }
    try {
      navigator.mediaSession.setActionHandler('enterpictureinpicture', () => {
        openPip({ auto: true });
      });
    } catch {
      // Browser doesn't support enterpictureinpicture action handler
    }

    const handleVisibility = () => {
      if (document.visibilityState === 'visible' && autoOpenedRef.current) {
        closePip();
      }
    };
    document.addEventListener('visibilitychange', handleVisibility);

    return () => {
      document.removeEventListener('visibilitychange', handleVisibility);
      try {
        navigator.mediaSession.setActionHandler('enterpictureinpicture', null);
      } catch {
        // ignore cleanup error
      }
    };
  }, [supported, openPip, closePip]);

  // Always close the PiP pill when leaving the meeting room.
  useEffect(() => closePip, [closePip]);

  const portal =
    pipWindow && !pipWindow.closed
      ? createPortal(
          <div className="pill" role="toolbar" aria-label="Kizuna quick controls">
            <div className="brand">
              <span>Kizuna</span>
              <span className="kanji" aria-hidden="true">
                絆
              </span>
            </div>

            <div className="actions">
              <button
                type="button"
                disabled={pendingToggle === 'mic'}
                onClick={onToggleMic}
                className={isMicrophoneEnabled ? '' : 'muted'}
                title={isMicrophoneEnabled ? 'Mute microphone' : 'Unmute microphone'}
                aria-label={isMicrophoneEnabled ? 'Mute microphone' : 'Unmute microphone'}
              >
                {isMicrophoneEnabled ? <Mic size={16} /> : <MicOff size={16} />}
              </button>

              <button
                type="button"
                disabled={pendingToggle === 'cam'}
                onClick={onToggleCam}
                className={isCameraEnabled ? '' : 'muted'}
                title={isCameraEnabled ? 'Turn camera off' : 'Turn camera on'}
                aria-label={isCameraEnabled ? 'Turn camera off' : 'Turn camera on'}
              >
                {isCameraEnabled ? <Video size={16} /> : <VideoOff size={16} />}
              </button>

              {showScreenShare && (
                <button
                  type="button"
                  disabled={pendingToggle === 'screen'}
                  onClick={onToggleScreenShare}
                  className={isScreenShareEnabled ? 'active-share' : ''}
                  title={isScreenShareEnabled ? 'Stop sharing screen' : 'Share screen'}
                  aria-label={isScreenShareEnabled ? 'Stop sharing screen' : 'Share screen'}
                >
                  {isScreenShareEnabled ? (
                    <MonitorOff size={16} />
                  ) : (
                    <MonitorUp size={16} />
                  )}
                </button>
              )}
            </div>
          </div>,
          pipWindow.document.body
        )
      : null;

  return {
    isPipSupported: supported,
    isPipOpen: Boolean(pipWindow && !pipWindow.closed),
    togglePip: () => (pipWindow && !pipWindow.closed ? closePip() : openPip({ auto: false })),
    pipPortal: portal,
  };
}
