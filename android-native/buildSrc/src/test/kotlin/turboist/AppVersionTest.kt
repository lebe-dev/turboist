package turboist

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertTrue

class AppVersionTest {
    @Test
    fun `version name keeps the beta pre-release`() {
        assertEquals("1.22.0-beta.1", AppVersion.versionName("1.22.0-beta.1"))
    }

    @Test
    fun `version name drops a build suffix and surrounding whitespace`() {
        assertEquals("1.17.0", AppVersion.versionName("  1.17.0+abc1234\n"))
        assertEquals("1.22.0-beta.1", AppVersion.versionName("1.22.0-beta.1+abc1234"))
    }

    @Test
    fun `version name drops a suffix that is neither beta nor build metadata`() {
        assertEquals("1.17.0", AppVersion.versionName("1.17.0-dev"))
    }

    @Test
    fun `version code packs the three components and the stable channel`() {
        assertEquals(11_700_099, AppVersion.versionCode("1.17.0"))
        assertEquals(11_700_399, AppVersion.versionCode("1.17.3"))
        assertEquals(20_000_099, AppVersion.versionCode("2.0.0"))
    }

    @Test
    fun `version code orders betas below the release they lead to`() {
        assertEquals(12_200_001, AppVersion.versionCode("1.22.0-beta.1"))
        assertEquals(12_200_002, AppVersion.versionCode("1.22.0-beta.2"))
        assertEquals(12_200_010, AppVersion.versionCode("1.22.0-beta.10"))
        assertEquals(12_200_099, AppVersion.versionCode("1.22.0"))
    }

    @Test
    fun `version code is above the legacy encoding`() {
        // The previous formula packed the components into three decimal digits
        // each, so 1.21.0 was 1_021_000. Every code the new formula produces for
        // an existing release has to stay above it or the platform refuses the
        // upgrade as a downgrade.
        assertTrue(1_021_000 < AppVersion.versionCode("1.21.0"))
        assertTrue(AppVersion.versionCode("1.21.0") < AppVersion.versionCode("1.22.0-beta.1"))
    }

    @Test
    fun `version code grows monotonically with the release order`() {
        val ordered =
            listOf(
                "0.9.9",
                "1.0.0",
                "1.0.1",
                "1.2.0",
                "1.17.0",
                "1.21.0",
                "1.22.0-beta.1",
                "1.22.0-beta.2",
                "1.22.0",
                "2.0.0",
            )
        val codes = ordered.map(AppVersion::versionCode)
        assertEquals(codes.sorted(), codes)
    }

    @Test
    fun `version code ignores the build suffix`() {
        assertEquals(AppVersion.versionCode("1.17.0"), AppVersion.versionCode("1.17.0-dev"))
        assertEquals(AppVersion.versionCode("1.22.0-beta.1"), AppVersion.versionCode("1.22.0-beta.1+abc1234"))
    }

    @Test
    fun `a component wider than its digits is rejected`() {
        assertFailsWith<IllegalArgumentException> { AppVersion.versionCode("215.0.0") }
        assertFailsWith<IllegalArgumentException> { AppVersion.versionCode("1.100.0") }
        assertFailsWith<IllegalArgumentException> { AppVersion.versionCode("1.1.1000") }
    }

    @Test
    fun `a beta number outside its channel is rejected`() {
        assertFailsWith<IllegalArgumentException> { AppVersion.versionCode("1.22.0-beta.0") }
        assertFailsWith<IllegalArgumentException> { AppVersion.versionCode("1.22.0-beta.99") }
    }

    @Test
    fun `a code that does not fit in 32 bits is rejected`() {
        assertFailsWith<IllegalArgumentException> { AppVersion.versionCode("214.99.999") }
    }

    @Test
    fun `a malformed version is rejected`() {
        assertFailsWith<IllegalArgumentException> { AppVersion.versionCode("1.17") }
        assertFailsWith<IllegalArgumentException> { AppVersion.versionCode("v1.17.0") }
        assertFailsWith<IllegalArgumentException> { AppVersion.versionCode("") }
        assertFailsWith<IllegalArgumentException> { AppVersion.versionName("1.17") }
    }
}
