package media.watchmy.client.buildlogic

/** The largest version code Play accepts. */
internal const val MAX_PLAY_VERSION_CODE = 2_100_000_000

/**
 * What the Android TV bundle's version code adds to the app's (see [tvVersionCodeOf]). Patches
 * stop at 499, so the last five digits of every code [versionCodeOf] gives stay below it, and
 * a TV code, whose last five digits are 50,000 or more, never equals another bundle's.
 *
 * It was 1,000,000,000 for 2.9.1's and 2.10.0's TV bundles. Play called the first
 * "significantly higher than your previous version code" and, on the second, warned that the
 * app would run out of codes. Once a TV installs a code, no lower one can update it.
 */
internal const val TV_VERSION_CODE_OFFSET = 50_000

/**
 * The version code for major.minor.patch[-pre], in an order that matches the
 * tags': major × 10⁷ + minor × 10⁵ + patch × 100 + a last pair that puts the
 * pre-releases before their release (alpha.N is N, beta.N 30 + N, rc.N
 * 60 + N, the release 99). So 1.2.3-rc.1 is 10200361 and 1.2.3 is 10200399.
 * Majors go up to 99, which keeps every code inside Play's limit, and patches up
 * to 499, which leaves the rest of each minor's codes to the TV bundle.
 * The app's build file calls it with the release tag (`-PappVersion`);
 * `VersionCodeTest` pins the order and the bounds.
 */
fun versionCodeOf(version: String): Int {
    val match = Regex("""(\d+)\.(\d+)\.(\d+)(?:-(alpha|beta|rc)\.?(\d+)?)?""").matchEntire(version)
        ?: error("appVersion $version is not major.minor.patch, optionally with -alpha.N, -beta.N or -rc.N")
    val (major, minor, patch, pre, n) = match.destructured
    val number = n.ifEmpty { "0" }.toInt()
    require(major.toInt() <= 99 && minor.toInt() <= 99 && patch.toInt() <= 499 && number <= 29) {
        "appVersion $version is out of range for a version code (major ≤ 99, minor ≤ 99, patch ≤ 499, pre-release ≤ 29)"
    }
    val last = when (pre) {
        "alpha" -> number
        "beta" -> 30 + number
        "rc" -> 60 + number
        else -> 99
    }
    return major.toInt() * 10_000_000 + minor.toInt() * 100_000 + patch.toInt() * 100 + last
}

/**
 * The version code of the bundle for Google Play's Android TV track (`-PtvOnly=true`): the
 * app's code plus [TV_VERSION_CODE_OFFSET], so 2.10.1's is 21050199. TV codes keep the tags'
 * order, and each is above its own release's phone code, so a TV that last got a release from
 * the phone track updates to that release's TV bundle. Play wants a code no other bundle of
 * the app has ever had, and the TV track's bundle is a build of its own.
 */
fun tvVersionCodeOf(version: String): Int = TV_VERSION_CODE_OFFSET + versionCodeOf(version)
