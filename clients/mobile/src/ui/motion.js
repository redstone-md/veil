// Motion, on the same scale as the desktop app and the panel
// (transitions-dev tokens): durations, the ease-out curve, and the
// layout animations the screens share. Reanimated follows the system's
// reduce-motion setting on its own (ReduceMotion.System).

import { Easing, FadeIn, FadeInLeft, FadeInRight, FadeOut, cubicBezier } from "react-native-reanimated";

export const DURATION = { micro: 80, quick: 150, fast: 250, medium: 350 };

const SMOOTH_OUT = [0.22, 1, 0.36, 1];
export const EASE_OUT = Easing.bezier(...SMOOTH_OUT);
/** The same curve for a CSS-style transition (transitionTimingFunction). */
export const CSS_EASE_OUT = cubicBezier(...SMOOTH_OUT);

// A screen opened from the one before it comes in from the right, and
// going back brings the parent in from the left. The screen being left
// fades out first, so the two never show through each other. It only
// fades: its exit is fixed when it last rendered, before the move that
// tells which way it goes.
const leave = FadeOut.duration(DURATION.quick).easing(EASE_OUT);
export const SCREEN = {
  forward: { entering: FadeInRight.duration(DURATION.fast).delay(DURATION.micro).easing(EASE_OUT), exiting: leave },
  back: { entering: FadeInLeft.duration(DURATION.fast).delay(DURATION.micro).easing(EASE_OUT), exiting: leave },
};

/** For a part of a screen that comes and goes with its state. */
export const APPEAR = {
  entering: FadeIn.duration(DURATION.fast).easing(EASE_OUT),
  exiting: FadeOut.duration(DURATION.quick).easing(EASE_OUT),
};
