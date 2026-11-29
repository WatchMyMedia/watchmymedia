plugins {
    alias(libs.plugins.wmm.android.library)
}

android {
    namespace = "media.watchmy.client.core.model"

    // More to watch's cases, shared with the Samsung, LG and Apple TV apps' tests: MoreToWatchTest reads them from
    // the web app's folder, and runs again when they change.
    val moreToWatchCases = rootProject.file("../web/src/lib/moreToWatch.cases.json")
    testOptions.unitTests.all { test ->
        test.systemProperty("wmm.moreToWatchCases", moreToWatchCases.absolutePath)
        test.inputs.file(moreToWatchCases).withPropertyName("moreToWatchCases").withPathSensitivity(PathSensitivity.NONE)
    }
}

dependencies {
    api(libs.kotlinx.coroutines.core)
    api(libs.androidx.media3.common)
    testImplementation(libs.junit)
    testImplementation(libs.kotlinx.coroutines.test)
    // Reads the shared cases' JSON, without the serialization plugin.
    testImplementation(libs.kotlinx.serialization.json)
}
