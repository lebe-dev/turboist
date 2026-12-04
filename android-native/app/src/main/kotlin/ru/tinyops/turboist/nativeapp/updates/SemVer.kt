package ru.tinyops.turboist.nativeapp.updates

/**
 * A release version, as the repository tags them: `X.Y.Z` or `X.Y.Z-beta.N`.
 *
 * Ordering is the whole point of this type. A build handed to a tester carries a
 * commit suffix (`1.22.0-beta.1+553b8e5`), and that suffix says where the build
 * came from rather than how new it is, so it is dropped before the tag is read.
 *
 * A beta of a version is older than that version: `1.22.0-beta.2` comes before
 * `1.22.0`, and the beta number is compared as a number, so `beta.10` follows
 * `beta.9` rather than `beta.1`.
 */
data class SemVer(
    val major: Int,
    val minor: Int,
    val patch: Int,
    val beta: Int? = null,
) : Comparable<SemVer> {
    /** Whether this is a pre-release, which only the beta channel accepts. */
    val isPrerelease: Boolean get() = beta != null

    override fun compareTo(other: SemVer): Int {
        val core = compareValuesBy(this, other, SemVer::major, SemVer::minor, SemVer::patch)
        if (core != 0) return core
        return when {
            beta == null && other.beta == null -> 0
            // The stable release is the one that comes after every beta of it.
            beta == null -> 1
            other.beta == null -> -1
            else -> beta.compareTo(other.beta)
        }
    }

    /** The canonical tag, which is also the name the release assets are built from. */
    override fun toString(): String =
        if (beta == null) {
            "$major.$minor.$patch"
        } else {
            "$major.$minor.$patch-beta.$beta"
        }

    companion object {
        private val PATTERN =
            Regex(
                """^(?<major>\d+)\.(?<minor>\d+)\.(?<patch>\d+)(?:-beta\.(?<beta>\d+))?$""",
            )

        /**
         * Reads a version, returning null for anything that is not one.
         *
         * A build stamp after `+` is ignored; a tag that does not match the
         * pattern is not a release this app can order, so a caller drops it
         * rather than guessing.
         */
        fun parseOrNull(text: String): SemVer? {
            val match = PATTERN.matchEntire(text.substringBefore('+').trim()) ?: return null
            val major = match.groups["major"]?.value?.toIntOrNull()
            val minor = match.groups["minor"]?.value?.toIntOrNull()
            val patch = match.groups["patch"]?.value?.toIntOrNull()
            val betaText = match.groups["beta"]?.value
            val beta = betaText?.toIntOrNull()
            if (betaText != null && beta == null) return null
            return if (major != null && minor != null && patch != null) {
                SemVer(major, minor, patch, beta)
            } else {
                null
            }
        }
    }
}
