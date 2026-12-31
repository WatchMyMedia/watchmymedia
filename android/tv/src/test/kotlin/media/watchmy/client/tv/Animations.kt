package media.watchmy.client.tv

import android.animation.ValueAnimator

/** Turns the TV's animations off, as its Remove animations setting does, for the rest of a test: Robolectric puts them back after it. */
fun turnAnimationsOff() {
    ValueAnimator::class.java.getMethod("setDurationScale", Float::class.javaPrimitiveType).invoke(null, 0f)
    check(!ValueAnimator.areAnimatorsEnabled())
}
