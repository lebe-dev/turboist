package ru.tinyops.turboist.nativeapp.search

import kotlin.test.Test
import kotlin.test.assertFalse
import kotlin.test.assertTrue

/**
 * How a typed query meets a title outside the word index.
 *
 * Projects are few and their names are written the way people say them, so the
 * comparison drops case and punctuation rather than asking the user to
 * reproduce either.
 */
class TitleSearchTest {
    @Test
    fun `a joined spelling finds a name written in parts`() {
        assertTrue("V-Board".matchesSearchQuery("vboard"))
        assertTrue("V-Board".matchesSearchQuery("V-BOARD"))
    }

    @Test
    fun `spacing and punctuation on either side are separators`() {
        assertTrue("V-Board".matchesSearchQuery("v board"))
        assertTrue("Move house".matchesSearchQuery("movehouse"))
        assertTrue("c++ rewrite".matchesSearchQuery("crewrite"))
    }

    @Test
    fun `case is ignored in both of the product's languages`() {
        assertTrue("Website".matchesSearchQuery("WEB"))
        assertTrue("Купить молоко".matchesSearchQuery("молоко"))
    }

    @Test
    fun `a query with nothing to compare matches everything`() {
        assertTrue("Website".matchesSearchQuery(" - "))
        assertTrue("Website".matchesSearchQuery(""))
    }

    @Test
    fun `letters out of order do not match`() {
        assertFalse("V-Board".matchesSearchQuery("boardv"))
        assertFalse("Website".matchesSearchQuery("web shop"))
    }
}
