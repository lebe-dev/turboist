package ru.tinyops.turboist.nativeapp.updates

import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import ru.tinyops.turboist.nativeapp.di.ApplicationScope
import ru.tinyops.turboist.nativeapp.di.ForegroundState
import ru.tinyops.turboist.nativeapp.di.SelfUpdateEnabled
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import javax.inject.Inject
import javax.inject.Singleton

/** What the app knows about a new release right now. */
sealed interface UpdateCheckState {
    /** Nothing has been asked yet in this process. */
    data object Idle : UpdateCheckState

    /** A request to GitHub is in flight. */
    data object Checking : UpdateCheckState

    /** The release list was read and holds nothing newer than this build. */
    data object UpToDate : UpdateCheckState

    /** A newer release exists and can be installed. */
    data class Available(
        val release: UpdateRelease,
    ) : UpdateCheckState

    /** GitHub refused the request because this device has asked too often. */
    data class RateLimited(
        val retryAfterSeconds: Long?,
    ) : UpdateCheckState

    /** The check did not produce an answer. */
    data class Failed(
        val failure: UpdateFailure,
    ) : UpdateCheckState
}

/**
 * The one thing that checks for updates.
 *
 * It owns the two switches as they are written, the repeating background job,
 * the check run when the app comes to the front, and the state the screen
 * renders. Keeping all of that in one place is what makes the promise that no
 * request leaves the device unless the user allowed it checkable: the same
 * object that reads the switches is the one that makes the request.
 *
 * Nothing is scheduled and no request is made by a build that cannot install an
 * APK of its own ([SelfUpdateEnabled]). A manual check is allowed with automatic
 * checks off, because the user asking is not the app deciding.
 */
@Singleton
class UpdateCoordinator
    @Inject
    constructor(
        private val source: UpdateReleaseSource,
        private val preferences: UpdatePreferences,
        private val schedule: UpdateSchedule,
        private val selfUpdateAllowed: SelfUpdateEnabled,
        val currentVersion: SemVer,
        @param:ForegroundState private val foreground: Flow<Boolean>,
        @param:ApplicationScope private val scope: CoroutineScope,
    ) {
        /** Whether this build can replace itself, and therefore whether any update UI belongs in it. */
        val selfUpdateEnabled: Boolean get() = selfUpdateAllowed.value

        /** The switches and bookkeeping the settings screen reads. */
        val settings: StateFlow<UpdateSettings> =
            preferences.settings.stateIn(scope, SharingStarted.Eagerly, UpdateSettings())

        private val started = AtomicBoolean(false)
        private val mutex = Mutex()
        private val current = MutableStateFlow<UpdateCheckState>(UpdateCheckState.Idle)

        /** What the screen renders and what a background check leaves behind for it. */
        val state: StateFlow<UpdateCheckState> = current.asStateFlow()

        /**
         * Starts following the switches and the app's time in front, once.
         *
         * Read from the stored settings rather than from [settings] so the first
         * value acted on is the user's, not a placeholder that would cancel and
         * re-enqueue the repeating job on every launch.
         */
        fun start() {
            if (!started.compareAndSet(false, true)) return
            if (!selfUpdateAllowed.value) {
                // A build that must never install a downloaded APK keeps no job,
                // whatever an earlier build on this device may have left behind.
                schedule.stopChecking()
                return
            }
            scope.launch {
                preferences.settings.collect { applySchedule(it) }
            }
            scope.launch {
                foreground.distinctUntilChanged().collect { inFront -> if (inFront) checkOnResume() }
            }
        }

        suspend fun setAutoCheck(enabled: Boolean) {
            preferences.setAutoCheck(enabled)
        }

        suspend fun setBetaChannel(enabled: Boolean) {
            preferences.setBetaChannel(enabled)
        }

        /**
         * Checks now because the user asked, whatever the automatic switch says.
         *
         * Returns the state it ended in so the caller can show the outcome next
         * to the button rather than wait for the stream.
         */
        suspend fun checkNow(): UpdateCheckState {
            if (!selfUpdateAllowed.value) return current.value
            return mutex.withLock { runCheck(preferences.read()) }
        }

        /**
         * Checks now only if the app has not checked recently.
         *
         * Called whenever the app comes to the front with automatic checks on.
         * Six hours is long enough that opening the app repeatedly costs nothing
         * and short enough that someone who leaves it open for a day still hears
         * about a release.
         */
        fun checkOnResume() {
            if (!selfUpdateAllowed.value) return
            scope.launch {
                mutex.withLock {
                    val settings = preferences.read()
                    if (!settings.autoCheck) return@withLock
                    val lastChecked = settings.lastCheckedAtEpochMs
                    if (lastChecked != null && System.currentTimeMillis() - lastChecked < FOREGROUND_THROTTLE_MILLIS) {
                        return@withLock
                    }
                    runCheck(settings)
                }
            }
        }

        /**
         * The check a scheduled job runs.
         *
         * The switch is read again here rather than trusted from when the job was
         * enqueued: a job can outlive the setting that created it, and a run that
         * went ahead would be a request the user had already turned off.
         */
        suspend fun runScheduledCheck() {
            if (!selfUpdateAllowed.value) return
            mutex.withLock {
                val settings = preferences.read()
                if (!settings.autoCheck) return@withLock
                runCheck(settings)
            }
        }

        /** Stops offering a release the user dismissed; a later release is offered again. */
        suspend fun skip(version: SemVer) {
            preferences.setSkippedVersion(version.toString())
            current.update { state ->
                when {
                    state is UpdateCheckState.Available && state.release.version == version -> UpdateCheckState.UpToDate
                    else -> state
                }
            }
        }

        private fun applySchedule(settings: UpdateSettings) {
            if (settings.autoCheck) schedule.keepChecking() else schedule.stopChecking()
        }

        private suspend fun runCheck(settings: UpdateSettings): UpdateCheckState {
            val previous = current.value
            current.value = UpdateCheckState.Checking
            val checkedAt = System.currentTimeMillis()
            val next =
                when (val lookup = source.latestRelease(currentVersion, settings.betaChannel, settings.etag)) {
                    is ReleaseLookup.Available -> {
                        preferences.recordCheck(checkedAt, lookup.etag)
                        offer(lookup.release, settings)
                    }
                    is ReleaseLookup.UpToDate -> {
                        preferences.recordCheck(checkedAt, lookup.etag)
                        UpdateCheckState.UpToDate
                    }
                    ReleaseLookup.NotModified -> {
                        // The list has not changed, so whatever the previous check
                        // found is still what is on offer.
                        preferences.recordCheck(checkedAt, etag = null)
                        if (previous is UpdateCheckState.Available) previous else UpdateCheckState.UpToDate
                    }
                    is ReleaseLookup.RateLimited -> UpdateCheckState.RateLimited(lookup.retryAfterSeconds)
                    is ReleaseLookup.Failed -> UpdateCheckState.Failed(lookup.failure)
                }
            current.value = next
            return next
        }

        private fun offer(
            release: UpdateRelease,
            settings: UpdateSettings,
        ): UpdateCheckState =
            if (settings.skippedVersion == release.version.toString()) {
                UpdateCheckState.UpToDate
            } else {
                UpdateCheckState.Available(release)
            }

        private companion object {
            /** How stale the last check has to be before coming to the front runs another. */
            val FOREGROUND_THROTTLE_MILLIS: Long = TimeUnit.HOURS.toMillis(6)
        }
    }
