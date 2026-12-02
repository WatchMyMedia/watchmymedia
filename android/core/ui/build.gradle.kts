plugins {
    alias(libs.plugins.wmm.android.library)
    alias(libs.plugins.wmm.android.compose)
}

android {
    namespace = "media.watchmy.client.core.ui"
    testOptions {
        // Robolectric needs the resources (Inter) for the Compose tests.
        unitTests.isIncludeAndroidResources = true
    }
    // Compose lint findings in code written before the rules were added (README, "Build conventions").
    lint { baseline = file("lint-baseline.xml") }
}

dependencies {
    api(project(":core:model"))
    api(platform(libs.androidx.compose.bom))
    // Modifier.onBack registers with the window's OnBackPressedDispatcher.
    implementation(libs.androidx.activity.compose)
    api(libs.androidx.compose.adaptive)
    api(libs.androidx.compose.ui)
    api(libs.androidx.compose.ui.graphics)
    api(libs.androidx.compose.foundation)
    api(libs.androidx.compose.material3)
    api(libs.androidx.compose.ui.tooling.preview)
    api(libs.androidx.lifecycle.runtime.compose)
    api(libs.androidx.lifecycle.viewmodel.compose)
    api(libs.androidx.media3.common)
    api(libs.coil.compose)
    implementation(libs.coil.network.okhttp)
    debugImplementation(libs.androidx.compose.ui.tooling)
    testImplementation(libs.androidx.compose.ui.test.junit4)
    testImplementation(libs.androidx.compose.ui.test.manifest)
    testImplementation(libs.junit)
    testImplementation(libs.okhttp)
    testImplementation(libs.okhttp.mockwebserver)
    testImplementation(libs.robolectric)
}

// TypedCharactersTest reads the phone's, tablet's and TV's sources, and the
// words they share: they are its inputs, so a change there runs it again
// rather than finding it up to date.
tasks.withType<Test>().configureEach {
    inputs.files(
        fileTree(rootDir) {
            include("mobile/src/main/kotlin/**/*.kt", "tv/src/main/kotlin/**/*.kt", "core/ui/src/main/kotlin/**/*.kt", "core/model/src/main/kotlin/**/*.kt", "core/presentation/src/main/kotlin/**/*.kt")
        },
    ).withPathSensitivity(PathSensitivity.RELATIVE).withPropertyName("uiSources")
}
