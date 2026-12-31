package media.watchmy.client.ui.components

import android.animation.ValueAnimator
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember

/**
 * Whether the person has turned the device's animations off (Remove
 * animations, or an animator duration scale of 0): nothing slides, glides or
 * sweeps then. Fades may stay.
 */
@Composable
fun rememberReducedMotion(): Boolean = remember { !ValueAnimator.areAnimatorsEnabled() }
