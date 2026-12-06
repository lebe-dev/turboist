package ru.tinyops.turboist.nativeapp.updates

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** The ordering a release check depends on, and the tags it must refuse. */
class SemVerTest {
    @Test
    fun `a release tag is read into its parts`() {
        assertEquals(SemVer(1, 22, 0), SemVer.parseOrNull("1.22.0"))
        assertEquals(SemVer(1, 22, 0, beta = 3), SemVer.parseOrNull("1.22.0-beta.3"))
    }

    @Test
    fun `a build stamp does not change the version`() {
        assertEquals(SemVer(1, 22, 0), SemVer.parseOrNull("1.22.0+553b8e5"))
        assertEquals(SemVer(1, 22, 0, beta = 1), SemVer.parseOrNull("1.22.0-beta.1+553b8e5"))
    }

    @Test
    fun `anything that is not a release tag is refused`() {
        listOf(
            "",
            "1",
            "1.22",
            "1.22.0.1",
            "v1.22.0",
            "1.22.0-rc.1",
            "1.22.0-beta",
            "1.22.0-beta.x",
            "1.22.0-beta.1.2",
            "not a version",
        ).forEach { tag ->
            assertNull(SemVer.parseOrNull(tag), tag)
        }
    }

    @Test
    fun `a beta of a version is older than that version`() {
        assertTrue(SemVer.parseOrNull("1.22.0-beta.1")!! < SemVer.parseOrNull("1.22.0")!!)
    }

    @Test
    fun `betas are ordered by their number, not as text`() {
        assertTrue(SemVer.parseOrNull("1.22.0-beta.2")!! < SemVer.parseOrNull("1.22.0-beta.10")!!)
        assertTrue(SemVer.parseOrNull("1.22.0-beta.1")!! < SemVer.parseOrNull("1.22.0-beta.2")!!)
    }

    @Test
    fun `the three numbers are compared in order`() {
        assertTrue(SemVer.parseOrNull("1.9.0")!! < SemVer.parseOrNull("1.10.0")!!)
        assertTrue(SemVer.parseOrNull("1.22.9")!! < SemVer.parseOrNull("1.23.0")!!)
        assertTrue(SemVer.parseOrNull("2.0.0")!! > SemVer.parseOrNull("1.99.99")!!)
        assertEquals(SemVer.parseOrNull("1.22.0")!!, SemVer.parseOrNull("1.22.0+abc")!!)
    }

    @Test
    fun `a parsed version prints back as its canonical tag`() {
        assertEquals("1.22.0", SemVer.parseOrNull("1.22.0+abc")!!.toString())
        assertEquals("1.22.0-beta.4", SemVer.parseOrNull("1.22.0-beta.4")!!.toString())
        assertTrue(SemVer.parseOrNull("1.22.0-beta.4")!!.isPrerelease)
        assertFalse(SemVer.parseOrNull("1.22.0")!!.isPrerelease)
    }
}
