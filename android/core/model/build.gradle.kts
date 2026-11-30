plugins {
    alias(libs.plugins.wmm.android.library)
}

android {
    namespace = "media.watchmy.client.core.model"

    // More to watch's cases, shared with the Samsung, LG and Apple TV apps' tests: MoreToWatchTest reads them from
    // the web app's folder, and runs again when they change. Search settings' cases are shared the same way, with
    // the web app's and the Apple apps' searches (SettingsSearchTest).
    val moreToWatchCases = rootProject.file("../web/src/lib/moreToWatch.cases.json")
    val settingsSearchCases = rootProject.file("../web/src/lib/settingsSearch.cases.json")
    testOptions.unitTests.all { test ->
        test.systemProperty("wmm.moreToWatchCases", moreToWatchCases.absolutePath)
        test.inputs.file(moreToWatchCases).withPropertyName("moreToWatchCases").withPathSensitivity(PathSensitivity.NONE)
        test.systemProperty("wmm.settingsSearchCases", settingsSearchCases.absolutePath)
        test.inputs.file(settingsSearchCases).withPropertyName("settingsSearchCases").withPathSensitivity(PathSensitivity.NONE)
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
