package ru.tinyops.turboist.nativeapp.updates

import android.content.Intent
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.launch
import javax.inject.Inject

/**
 * Everything the update settings group and the update banner draw.
 *
 * One state rather than three so both surfaces always agree about what is being
 * offered and how far an install has got. [enabled] is false in a build that
 * cannot replace its own APK, and the composables draw nothing at all then.
 */
data class UpdateUiState(
    val enabled: Boolean = false,
    val currentVersion: String = "",
    val autoCheck: Boolean = false,
    val betaChannel: Boolean = false,
    val lastCheckedAtEpochMs: Long? = null,
    val check: UpdateCheckState = UpdateCheckState.Idle,
    val install: UpdateInstallState = UpdateInstallState.Idle,
) {
    /** The release on offer, if a check found one. */
    val available: UpdateRelease?
        get() = (check as? UpdateCheckState.Available)?.release
}

/** What the update surfaces do when the user acts on them. */
data class UpdateCallbacks(
    val onSetAutoCheck: (Boolean) -> Unit = {},
    val onSetBetaChannel: (Boolean) -> Unit = {},
    val onCheckNow: () -> Unit = {},
    val onInstall: (UpdateRelease) -> Unit = {},
    val onLater: (UpdateRelease) -> Unit = {},
    val onLaunchIntent: (Intent) -> Unit = {},
)

/**
 * The update switches, the current check and the current install, as one stream.
 *
 * The coordinator owns all three, so this holds no state of its own: a switch
 * turned here is written where the check reads it, and a download started here
 * is the same one the banner shows.
 */
@HiltViewModel
class UpdateSettingsViewModel
    @Inject
    constructor(
        private val updates: UpdateCoordinator,
    ) : ViewModel() {
        val state: StateFlow<UpdateUiState> =
            combine(updates.settings, updates.state, updates.install) { settings, check, install ->
                UpdateUiState(
                    enabled = updates.selfUpdateEnabled,
                    currentVersion = updates.currentVersion.toString(),
                    autoCheck = settings.autoCheck,
                    betaChannel = settings.betaChannel,
                    lastCheckedAtEpochMs = settings.lastCheckedAtEpochMs,
                    check = check,
                    install = install,
                )
            }.stateIn(
                scope = viewModelScope,
                started = SharingStarted.WhileSubscribed(SUBSCRIBE_TIMEOUT_MILLIS),
                initialValue =
                    UpdateUiState(
                        enabled = updates.selfUpdateEnabled,
                        currentVersion = updates.currentVersion.toString(),
                    ),
            )

        fun setAutoCheck(enabled: Boolean) {
            viewModelScope.launch { updates.setAutoCheck(enabled) }
        }

        fun setBetaChannel(enabled: Boolean) {
            viewModelScope.launch { updates.setBetaChannel(enabled) }
        }

        fun checkNow() {
            viewModelScope.launch { updates.checkNow() }
        }

        fun install(release: UpdateRelease) {
            updates.downloadAndInstall(release)
        }

        fun dismiss(release: UpdateRelease) {
            viewModelScope.launch { updates.skip(release.version) }
        }

        private companion object {
            const val SUBSCRIBE_TIMEOUT_MILLIS = 5_000L
        }
    }
