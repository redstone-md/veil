// Material 3 color roles for Paper, light and dark, following the
// system. Every role is neutral: the one hue in the app is the green
// the connect screen turns while the tunnel is up (connectedTheme).
// Every role Paper reads is set, so none falls back to its purple.

import { MD3DarkTheme, MD3LightTheme } from "react-native-paper";

const NEUTRAL = {
  light: {
    surface: "#f9f9f8", surfaceLow: "#f3f3f2", surfaceContainer: "#ededec",
    surfaceHigh: "#e6e6e5", surfaceHighest: "#e0e0df",
    onSurface: "#1a1c1c", onSurfaceVariant: "#46494a",
    outline: "#75797a", outlineVariant: "#c5c8c8",
    primary: "#2b2d2e", onPrimary: "#ffffff",
    secondaryContainer: "#dee0e0", onSecondaryContainer: "#1a1c1c",
    inverseSurface: "#2f3131", inverseOnSurface: "#f0f1f0",
    error: "#ba1a1a", onError: "#ffffff", errorContainer: "#ffdad6", onErrorContainer: "#410002",
    disabledContainer: "rgba(26, 28, 28, 0.12)", disabledContent: "rgba(26, 28, 28, 0.38)",
  },
  dark: {
    surface: "#121414", surfaceLow: "#1a1c1c", surfaceContainer: "#1e2020",
    surfaceHigh: "#282a2a", surfaceHighest: "#333535",
    onSurface: "#e3e3e2", onSurfaceVariant: "#c5c8c8",
    outline: "#8f9292", outlineVariant: "#444849",
    primary: "#e3e3e2", onPrimary: "#1a1c1c",
    secondaryContainer: "#3b3d3e", onSecondaryContainer: "#e3e3e2",
    inverseSurface: "#e3e3e2", inverseOnSurface: "#2f3131",
    error: "#ffb4ab", onError: "#690005", errorContainer: "#93000a", onErrorContainer: "#ffdad6",
    disabledContainer: "rgba(227, 227, 226, 0.12)", disabledContent: "rgba(227, 227, 226, 0.38)",
  },
};

// The connected field: the surface and everything drawn on it turn green.
const CONNECTED = {
  light: {
    surface: "#c9edd5", onSurface: "#06301a", onSurfaceVariant: "#2b5a40",
    outlineVariant: "rgba(6, 48, 26, 0.18)",
    secondaryContainer: "#a8dbb9", onSecondaryContainer: "#06301a",
  },
  dark: {
    surface: "#0d3a22", onSurface: "#d4f6df", onSurfaceVariant: "#94cfa8",
    outlineVariant: "rgba(212, 246, 223, 0.18)",
    secondaryContainer: "#1f5638", onSecondaryContainer: "#d4f6df",
  },
};

// Paper's role set from a palette. Primary, secondary and tertiary all
// stay on the neutral ramp.
function paperColors(p) {
  return {
    primary: p.primary, onPrimary: p.onPrimary,
    primaryContainer: p.secondaryContainer, onPrimaryContainer: p.onSecondaryContainer,
    secondary: p.onSurfaceVariant, onSecondary: p.surface,
    secondaryContainer: p.secondaryContainer, onSecondaryContainer: p.onSecondaryContainer,
    tertiary: p.onSurfaceVariant, onTertiary: p.surface,
    tertiaryContainer: p.secondaryContainer, onTertiaryContainer: p.onSecondaryContainer,
    surface: p.surface, onSurface: p.onSurface,
    surfaceVariant: p.surfaceHighest, onSurfaceVariant: p.onSurfaceVariant,
    surfaceContainerHighest: p.surfaceHighest,
    surfaceDisabled: p.disabledContainer, onSurfaceDisabled: p.disabledContent,
    background: p.surface, onBackground: p.onSurface,
    outline: p.outline, outlineVariant: p.outlineVariant,
    inverseSurface: p.inverseSurface, inverseOnSurface: p.inverseOnSurface, inversePrimary: p.secondaryContainer,
    error: p.error, onError: p.onError, errorContainer: p.errorContainer, onErrorContainer: p.onErrorContainer,
    shadow: "#000000", scrim: "#000000", backdrop: "rgba(0, 0, 0, 0.4)",
    elevation: {
      level0: "transparent",
      level1: p.surfaceLow,
      level2: p.surfaceContainer,
      level3: p.surfaceHigh,
      level4: p.surfaceHigh,
      level5: p.surfaceHighest,
    },
  };
}

const theme = (base, palette) => ({ ...base, colors: paperColors(palette) });

const THEMES = {
  light: {
    app: theme(MD3LightTheme, NEUTRAL.light),
    connected: theme(MD3LightTheme, { ...NEUTRAL.light, ...CONNECTED.light }),
  },
  dark: {
    app: theme(MD3DarkTheme, NEUTRAL.dark),
    connected: theme(MD3DarkTheme, { ...NEUTRAL.dark, ...CONNECTED.dark }),
  },
};

/** The app's theme for a system color scheme ("dark", else light). */
export const appTheme = (scheme) => THEMES[scheme === "dark" ? "dark" : "light"].app;

/** The connect screen's theme while the tunnel is up. */
export const connectedTheme = (scheme) => THEMES[scheme === "dark" ? "dark" : "light"].connected;
