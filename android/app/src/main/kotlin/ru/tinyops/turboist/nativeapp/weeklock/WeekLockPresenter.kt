package ru.tinyops.turboist.nativeapp.weeklock

import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.launch
import ru.tinyops.turboist.core.model.WeekLock
import ru.tinyops.turboist.core.model.diagnostics.Faults
import java.time.Instant

/** What the Week lock control says back after the user acted on it. */
enum class WeekLockMessage {
    /** The lock is on until Monday. */
    LOCKED,

    /** The lock could not be turned on. */
    FAILED,
}

/**
 * The weekly focus lock, as the control on the Planning screen reads and changes it.
 */
class WeekLockPresenter(
    private val scope: CoroutineScope,
    weekLockEnabled: Flow<Boolean>,
    lockUntil: Flow<Long?>,
    now: Flow<Instant>,
    private val lockWeek: suspend () -> Unit,
) {
    /** Whether the Planning screen should offer the lock button. */
    val enabled: StateFlow<Boolean> =
        weekLockEnabled
            .distinctUntilChanged()
            .stateIn(scope, SharingStarted.Eagerly, false)

    /** Whether a weekly lock runs right now. */
    val active: StateFlow<Boolean> =
        combine(lockUntil, now) { until, at -> WeekLock.isActive(until, at.toEpochMilli()) }
            .distinctUntilChanged()
            .stateIn(scope, SharingStarted.Eagerly, false)

    private val outgoing = MutableSharedFlow<WeekLockMessage>(extraBufferCapacity = 1)

    /** One message per act of the user, to be shown once. */
    val messages: SharedFlow<WeekLockMessage> = outgoing.asSharedFlow()

    /** Turns the lock on. A running lock is left as it is and nothing is said. */
    @Suppress("TooGenericExceptionCaught")
    fun lock() {
        if (active.value) return
        scope.launch {
            try {
                lockWeek()
                outgoing.emit(WeekLockMessage.LOCKED)
            } catch (failure: RuntimeException) {
                Faults.report("weeklock", "Turning the Week lock on failed", failure)
                outgoing.emit(WeekLockMessage.FAILED)
            }
        }
    }
}
