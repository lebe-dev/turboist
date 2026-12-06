package ru.tinyops.turboist.nativeapp.updates

import android.content.Intent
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
import java.io.File
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicReference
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
 * Where downloading and handing a release to the installer is right now.
 *
 * The states are the whole of what the screen shows after the user taps install:
 * how far the download has got, that the digest is being checked, that Android
 * needs a permission first, that the package installer can be opened, or that
 * nothing installable came out of the attempt.
 */
sealed interface UpdateInstallState {
    /** Nothing has been downloaded in this process. */
    data object Idle : UpdateInstallState

    /** The APK is arriving; [totalBytes] is null when the server did not say how large it is. */
    data class Downloading(
        val version: SemVer,
        val downloadedBytes: Long,
        val totalBytes: Long?,
    ) : UpdateInstallState

    /** The APK has arrived and its SHA-256 is being checked. */
    data class Verifying(
        val version: SemVer,
    ) : UpdateInstallState

    /** The APK is verified, but Android needs the user to allow installs from this app first. */
    data class NeedsPermission(
        val version: SemVer,
        val settingsIntent: Intent,
    ) : UpdateInstallState

    /** The APK is verified and the system package installer can be opened. */
    data class ReadyToInstall(
        val version: SemVer,
        val installIntent: Intent,
    ) : UpdateInstallState

    /** The download or the handoff produced nothing installable. */
    data class Failed(
        val failure: UpdateDownloadFailure,
    ) : UpdateInstallState
}

/**
 * The one thing that checks for updates and installs one.
 *
 * It owns the two switches as they are written, the repeating background job,
 * the check run when the app comes to the front, the download the user asked
 * for, and the state the screen renders. Keeping all of that in one place is
 * what makes the promise that no request leaves the device unless the user
 * allowed it checkable: the same object that reads the switches is the one that
 * makes the request.
 *
 * Nothing is scheduled, no request is made, and no APK is downloaded by a build
 * that cannot install one of its own ([SelfUpdateEnabled]). A manual check is
 * allowed with automatic checks off, because the user asking is not the app
 * deciding.
 */
@Singleton
class UpdateCoordinator
    @Inject
    constructor(
        private val source: UpdateReleaseSource,
        private val preferences: UpdatePreferences,
        private val schedule: UpdateSchedule,
        private val selfUpdateAllowed: SelfUpdateEnabled,
        private val downloader: ApkDownloader,
        private val installer: ApkInstaller,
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

        private val installation = UpdateInstallSession(downloader, installer, scope)

        /** The download the user started, and where it got to. */
        val install: StateFlow<UpdateInstallState> get() = installation.state

        /**
         * Downloads [release], verifies it and hands it to the package installer.
         *
         * The work runs in the background and reports through [install]. Calling
         * this again with the same release after the user returns from the
         * permission screen does not download the APK a second time: the verified
         * copy is still in the cache, so only the permission is read again.
         */
        fun downloadAndInstall(release: UpdateRelease) {
            if (!selfUpdateAllowed.value) return
            installation.start(release)
        }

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
                        if (settings.skippedVersion == lookup.release.version.toString()) {
                            UpdateCheckState.UpToDate
                        } else {
                            UpdateCheckState.Available(lookup.release)
                        }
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

        private companion object {
            /** How stale the last check has to be before coming to the front runs another. */
            val FOREGROUND_THROTTLE_MILLIS: Long = TimeUnit.HOURS.toMillis(6)
        }
    }

/**
 * The download and install handoff behind [UpdateCoordinator.install].
 *
 * Separate from the check: once a release has been offered the two have nothing
 * left to tell each other. One download runs at a time, and a verified file is
 * kept until the permission to install packages is granted.
 */
private class UpdateInstallSession(
    private val downloader: ApkDownloader,
    private val installer: ApkInstaller,
    private val scope: CoroutineScope,
) {
    private val installState = MutableStateFlow<UpdateInstallState>(UpdateInstallState.Idle)
    private val downloading = AtomicBoolean(false)
    private val waiting = AtomicReference<PendingInstall?>(null)

    val state: StateFlow<UpdateInstallState> = installState.asStateFlow()

    /**
     * Downloads [release], or only re-reads the permission when its verified copy
     * is already waiting. A call made while a download is running is ignored.
     */
    fun start(release: UpdateRelease) {
        val pending = waiting.get()
        if (pending != null && pending.version == release.version && pending.file.isFile) {
            installState.value = handoff(pending)
            return
        }
        if (!downloading.compareAndSet(false, true)) return
        waiting.set(null)
        scope.launch {
            try {
                follow(downloader.download(release), release.version)
            } finally {
                downloading.set(false)
            }
        }
    }

    private suspend fun follow(
        states: Flow<UpdateDownloadState>,
        version: SemVer,
    ) {
        states.collect { state ->
            when (state) {
                is UpdateDownloadState.Downloading ->
                    installState.value =
                        UpdateInstallState.Downloading(version, state.downloadedBytes, state.totalBytes)
                is UpdateDownloadState.Verifying -> installState.value = UpdateInstallState.Verifying(version)
                is UpdateDownloadState.Verified -> {
                    val pending = PendingInstall(version, state.file)
                    waiting.set(pending)
                    installState.value = handoff(pending)
                }
                is UpdateDownloadState.Failed -> installState.value = UpdateInstallState.Failed(state.failure)
            }
        }
    }

    /** What the screen launches for a verified file, given the permission as it is now. */
    private fun handoff(pending: PendingInstall): UpdateInstallState =
        try {
            when (val next = installer.handoff(pending.file)) {
                is InstallHandoff.NeedsPermission ->
                    UpdateInstallState.NeedsPermission(pending.version, next.settingsIntent)
                is InstallHandoff.Ready -> UpdateInstallState.ReadyToInstall(pending.version, next.installIntent)
            }
        } catch (_: IllegalArgumentException) {
            // The provider refuses files outside the paths it shares; without
            // a readable URI there is nothing the installer could open.
            UpdateInstallState.Failed(UpdateDownloadFailure.STORAGE)
        }

    /** A verified APK held for when the install permission arrives. */
    private data class PendingInstall(
        val version: SemVer,
        val file: File,
    )
}
