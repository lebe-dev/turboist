package turboist

/**
 * Derivation of the Android version fields from the repository-root `VERSION`
 * file, so the native client can never drift from the server it talks to.
 *
 * The file holds a semantic version, optionally with a beta pre-release and a
 * build suffix (`1.17.0`, `1.22.0-beta.1`, `1.22.0-beta.1+abc1234`). The beta
 * number orders the pre-releases that lead up to a release; the build suffix
 * identifies a build and never affects ordering.
 */
object AppVersion {
    private const val PATCH_SCALE: Int = 100
    private const val MINOR_SCALE: Int = 100_000
    private const val MAJOR_SCALE: Int = 10_000_000

    /** The channel offset of a release that is not a beta. */
    private const val STABLE_CHANNEL: Int = 99

    /** Largest value any single component may take, given the scale factors above. */
    const val MAX_MAJOR: Int = 214
    const val MAX_MINOR: Int = 99
    const val MAX_PATCH: Int = 999
    const val MAX_BETA_NUMBER: Int = 98

    private val VERSION = Regex("""^(\d+)\.(\d+)\.(\d+)(?:-beta\.(\d+))?(?:[+-].*)?$""")

    /**
     * The version a build shows to the user: `major.minor.patch`, with the
     * `-beta.N` pre-release kept and every other suffix dropped.
     */
    fun versionName(raw: String): String {
        val version = parse(raw)
        val base = "${version.major}.${version.minor}.${version.patch}"
        return version.beta?.let { "$base-beta.$it" } ?: base
    }

    /**
     * Maps a version onto a single ascending integer, so that a newer build
     * always yields a larger code than every build before it.
     *
     * The low two digits order the channel: a beta takes its own number and a
     * release takes 99, so `1.22.0-beta.1 < 1.22.0-beta.2 < 1.22.0`. Each
     * component is capped at the width of its digits; a wider component would
     * carry into its neighbour and break that ordering, so it is rejected.
     */
    fun versionCode(raw: String): Int {
        val version = parse(raw)
        val code =
            version.major.toLong() * MAJOR_SCALE +
                version.minor.toLong() * MINOR_SCALE +
                version.patch.toLong() * PATCH_SCALE +
                (version.beta ?: STABLE_CHANNEL)
        require(code <= Int.MAX_VALUE) {
            "the version code $code does not fit in 32 bits: ${raw.trim()}"
        }
        return code.toInt()
    }

    private fun parse(raw: String): Parsed {
        val trimmed = raw.trim()
        require(trimmed.isNotEmpty()) { "VERSION is empty" }
        val match = VERSION.matchEntire(trimmed)
            ?: throw IllegalArgumentException(
                "VERSION must be major.minor.patch with an optional beta or build suffix, got: $trimmed",
            )
        val (majorText, minorText, patchText, betaText) = match.destructured
        return Parsed(
            major = component(majorText, "major", 0..MAX_MAJOR, trimmed),
            minor = component(minorText, "minor", 0..MAX_MINOR, trimmed),
            patch = component(patchText, "patch", 0..MAX_PATCH, trimmed),
            beta = if (betaText.isEmpty()) null else component(betaText, "beta number", 1..MAX_BETA_NUMBER, trimmed),
        )
    }

    private fun component(
        text: String,
        name: String,
        range: IntRange,
        raw: String,
    ): Int {
        val value = text.toIntOrNull()
            ?: throw IllegalArgumentException("the $name is out of range in: $raw")
        require(value in range) {
            "the $name $value is outside ${range.first}..${range.last} in: $raw"
        }
        return value
    }

    private data class Parsed(
        val major: Int,
        val minor: Int,
        val patch: Int,
        val beta: Int?,
    )
}

/**
 * Composition of the version string a build shows to the user.
 *
 * A build made from the repository state alone shows the bare version. A build
 * a person is handed - a release artifact, or one sideloaded from a working
 * tree - additionally carries the commit it was built from, so a bug report
 * identifies the exact code that produced it. The suffix is a build identifier
 * and never affects ordering, which is why the numeric code above drops it.
 */
fun AppVersion.buildVersionName(
    raw: String,
    buildStamp: String?,
): String {
    val version = versionName(raw)
    val stamp = buildStamp?.trim().orEmpty()
    if (stamp.isEmpty()) return version
    require(stamp.all { it.isLetterOrDigit() || it == '.' }) {
        "the build stamp may only hold letters, digits and dots, got: $stamp"
    }
    return "$version+$stamp"
}
