package media.watchmy.client.ui

import androidx.compose.runtime.staticCompositionLocalOf

/**
 * True on an Amazon Fire TV, for the few words that name Google's own there
 * and for what finding servers has to ask. The app provides it; everywhere
 * else, and in a screen on its own in a test, it is false.
 */
@Suppress("ComposeCompositionLocalUsage")
val LocalFireTv = staticCompositionLocalOf { false }
