package media.watchmy.client.buildlogic

/** The largest version code Play accepts. */
internal const val MAX_PLAY_VERSION_CODE = 2_100_000_000

/**
 * What the Android TV bundle's version code adds to the app's (see [tvVersionCodeOf]), above
 * every code [versionCodeOf] gives, which stay below 1,000,000,000.
 *
 * Android TVs installed 2.9.1's TV bundle, 1020900199, from Play, and a TV never updates to a
 * lower code than the one it has, so every later TV code has to be above it. From 2.10.1 to
 * 3.2.0 the offset was 50,000 (3.2.0's TV code was 30250099), and Play refused that bundle
 * because no TV on 2.9.1 could have updated to it. The offset is a step taken once: from one
 * release to the next a TV code rises by what the phone's does, and the largest a tag gives,
 * 99.99.499's, is 1,999,949,999, inside Play's limit.
 */
internal const val TV_VERSION_CODE_OFFSET = 1_000_000_000

/**
 * The version code for major.minor.patch[-pre], in an order that matches the
 * tags': major × 10⁷ + minor × 10⁵ + patch × 100 + a last pair that puts the
 * pre-releases before their release (alpha.N is N, beta.N 30 + N, rc.N
 * 60 + N, the release 99). So 1.2.3-rc.1 is 10200361 and 1.2.3 is 10200399.
 * Majors go up to 99 and patches to 499, as the tags do (`apple/scripts/version.sh`),
 * which keeps every code, a TV bundle's too, inside Play's limit.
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
 * app's code plus [TV_VERSION_CODE_OFFSET], so 3.2.0's is 1030200099. TV codes keep the tags'
 * order, and each is above every phone code, so a TV that last got a release from the phone
 * track updates to any later TV bundle. Play wants a code no other bundle of the app has ever
 * had, and the TV track's bundle is a build of its own.
 */
fun tvVersionCodeOf(version: String): Int = TV_VERSION_CODE_OFFSET + versionCodeOf(version)
