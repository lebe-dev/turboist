package ru.tinyops.turboist.nativeapp.weeklock

import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.runTest
import org.junit.Test
import java.time.Instant
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

@OptIn(ExperimentalCoroutinesApi::class)
class WeekLockPresenterTest {
    private val now = Instant.parse("2026-03-11T12:00:00Z")
    private val nextMonday = Instant.parse("2026-03-16T00:00:00Z").toEpochMilli()

    private class Fixture(
        scope: TestScope,
        enabled: Boolean = true,
        until: Long? = null,
        at: Instant,
        failWith: RuntimeException? = null,
    ) {
        val enabled = MutableStateFlow(enabled)
        val until = MutableStateFlow(until)
        val clock = MutableStateFlow(at)
        var locks = 0
        val presenter =
            WeekLockPresenter(
                scope = scope.backgroundScope,
                weekLockEnabled = this.enabled,
                lockUntil = this.until,
                now = clock,
                lockWeek = {
                    locks++
                    failWith?.let { throw it }
                },
            )
    }

    @Test
    fun `no lock runs before one is turned on`() =
        runTest(UnconfinedTestDispatcher()) {
            val f = Fixture(this, until = null, at = now)
            assertFalse(f.presenter.active.value)
        }

    @Test
    fun `a lock runs until next Monday and the clock turns it off`() =
        runTest(UnconfinedTestDispatcher()) {
            val f = Fixture(this, until = nextMonday, at = now)
            assertTrue(f.presenter.active.value)

            f.clock.value = Instant.ofEpochMilli(nextMonday)

            assertFalse(f.presenter.active.value)
        }

    @Test
    fun `turning it on writes once and says so`() =
        runTest(UnconfinedTestDispatcher()) {
            val f = Fixture(this, until = null, at = now)
            val heard = mutableListOf<WeekLockMessage>()
            backgroundScope.launch { f.presenter.messages.collect { heard += it } }

            f.presenter.lock()
            f.until.value = nextMonday

            assertEquals(1, f.locks)
            assertEquals(listOf(WeekLockMessage.LOCKED), heard)
            assertTrue(f.presenter.active.value)
        }

    @Test
    fun `a running lock is not locked again`() =
        runTest(UnconfinedTestDispatcher()) {
            val f = Fixture(this, until = nextMonday, at = now)

            f.presenter.lock()

            assertEquals(0, f.locks)
        }

    @Test
    fun `a failed write is reported and leaves the lock off`() =
        runTest(UnconfinedTestDispatcher()) {
            val f = Fixture(this, until = null, at = now, failWith = IllegalStateException("disk full"))
            val heard = mutableListOf<WeekLockMessage>()
            backgroundScope.launch { f.presenter.messages.collect { heard += it } }

            f.presenter.lock()

            assertEquals(listOf(WeekLockMessage.FAILED), heard)
            assertFalse(f.presenter.active.value)
        }
}
