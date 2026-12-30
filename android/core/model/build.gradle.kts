plugins {
    alias(libs.plugins.wmm.android.library)
}

android {
    namespace = "media.watchmy.client.core.model"

    // Search settings' cases, shared with the web app's and the Apple apps' searches: SettingsSearchTest reads them
    // from the web app's folder, and runs again when they change.
    val settingsSearchCases = rootProject.file("../web/src/lib/settingsSearch.cases.json")
    // A page's selection's cases, the web app's: SelectionTest reads them the same way.
    val selectionCases = rootProject.file("../web/src/lib/selection.cases.json")
    testOptions.unitTests.all { test ->
        test.systemProperty("wmm.settingsSearchCases", settingsSearchCases.absolutePath)
        test.inputs.file(settingsSearchCases).withPropertyName("settingsSearchCases").withPathSensitivity(PathSensitivity.NONE)
        test.systemProperty("wmm.selectionCases", selectionCases.absolutePath)
        test.inputs.file(selectionCases).withPropertyName("selectionCases").withPathSensitivity(PathSensitivity.NONE)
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
