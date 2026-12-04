package ru.tinyops.turboist.nativeapp.updates.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.ErrorOutline
import androidx.compose.material.icons.outlined.SystemUpdate
import androidx.compose.material3.Badge
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.ListItem
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import ru.tinyops.turboist.nativeapp.R
import ru.tinyops.turboist.nativeapp.settings.ui.HintText
import ru.tinyops.turboist.nativeapp.settings.ui.SettingsGroup
import ru.tinyops.turboist.nativeapp.settings.ui.SettingsGroupLabel
import ru.tinyops.turboist.nativeapp.settings.ui.SettingsSwitchRow
import ru.tinyops.turboist.nativeapp.settings.ui.groupRowColors
import ru.tinyops.turboist.nativeapp.updates.UpdateCallbacks
import ru.tinyops.turboist.nativeapp.updates.UpdateCheckState
import ru.tinyops.turboist.nativeapp.updates.UpdateDownloadFailure
import ru.tinyops.turboist.nativeapp.updates.UpdateInstallState
import ru.tinyops.turboist.nativeapp.updates.UpdateRelease
import ru.tinyops.turboist.nativeapp.updates.UpdateSettingsViewModel
import ru.tinyops.turboist.nativeapp.updates.UpdateUiState
import java.text.DateFormat
import java.util.Date

/**
 * The update rows of the About section, for a build that can install itself.
 *
 * The two switches are the only settings: the check and the download are actions,
 * so they report beside the button instead of being remembered as choices.
 */
@Composable
internal fun UpdateSettingsGroup(
    modifier: Modifier = Modifier,
    viewModel: UpdateSettingsViewModel = hiltViewModel(),
) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    val context = LocalContext.current
    UpdateSettingsGroup(
        state = state,
        callbacks =
            UpdateCallbacks(
                onSetAutoCheck = viewModel::setAutoCheck,
                onSetBetaChannel = viewModel::setBetaChannel,
                onCheckNow = viewModel::checkNow,
                onInstall = viewModel::install,
                onLater = viewModel::dismiss,
                onLaunchIntent = { intent -> context.startActivity(intent) },
            ),
        modifier = modifier,
    )
}

/** The same rows, from a state the caller holds. */
@Composable
internal fun UpdateSettingsGroup(
    state: UpdateUiState,
    callbacks: UpdateCallbacks,
    modifier: Modifier = Modifier,
) {
    if (!state.enabled) return
    val scheme = MaterialTheme.colorScheme
    val release = state.available

    SettingsGroupLabel(stringResource(R.string.settings_updates_heading))
    HintText(stringResource(R.string.settings_updates_description))
    SettingsGroup(modifier = modifier) {
        row {
            SettingsSwitchRow(
                title = stringResource(R.string.settings_updates_autoCheckLabel),
                description = stringResource(R.string.settings_updates_autoCheckDescription),
                checked = state.autoCheck,
                onCheckedChange = callbacks.onSetAutoCheck,
            )
        }
        row {
            SettingsSwitchRow(
                title = stringResource(R.string.settings_updates_betaLabel),
                description = stringResource(R.string.settings_updates_betaDescription),
                checked = state.betaChannel,
                onCheckedChange = callbacks.onSetBetaChannel,
            )
        }
        row { CheckNowRow(state = state, currentVersion = state.currentVersion, onCheckNow = callbacks.onCheckNow) }
    }

    when (state.check) {
        UpdateCheckState.Checking -> Unit
        UpdateCheckState.UpToDate ->
            StatusRow(
                text = stringResource(R.string.settings_updates_upToDate),
                icon = { Icon(Icons.Outlined.SystemUpdate, contentDescription = null) },
            )

        is UpdateCheckState.RateLimited ->
            StatusRow(
                text = stringResource(R.string.settings_updates_rateLimited),
                tone = scheme.error,
                icon = { Icon(Icons.Outlined.ErrorOutline, contentDescription = null) },
                action = {
                    TextButton(onClick = callbacks.onCheckNow) {
                        Text(stringResource(R.string.app_retry))
                    }
                },
            )

        is UpdateCheckState.Failed ->
            StatusRow(
                text = stringResource(R.string.settings_updates_checkFailed),
                tone = scheme.error,
                icon = { Icon(Icons.Outlined.ErrorOutline, contentDescription = null) },
                action = {
                    TextButton(onClick = callbacks.onCheckNow) {
                        Text(stringResource(R.string.app_retry))
                    }
                },
            )

        is UpdateCheckState.Available -> {
            if (release != null) {
                AvailableCard(
                    release = release,
                    install = state.install,
                    onInstall = callbacks.onInstall,
                    onLater = callbacks.onLater,
                    onLaunchIntent = callbacks.onLaunchIntent,
                )
            }
        }

        UpdateCheckState.Idle -> Unit
    }
}

/** The version this build is, when it last asked, and the way to ask now. */
@Composable
private fun CheckNowRow(
    state: UpdateUiState,
    currentVersion: String,
    onCheckNow: () -> Unit,
) {
    ListItem(
        headlineContent = { Text(stringResource(R.string.settings_updates_checkNow)) },
        supportingContent = {
            Column {
                Text(stringResource(R.string.settings_updates_currentVersion, currentVersion))
                Text(lastCheckedText(state))
            }
        },
        leadingContent = { Icon(Icons.Outlined.SystemUpdate, contentDescription = null) },
        trailingContent = {
            if (state.check is UpdateCheckState.Checking) {
                CircularProgressIndicator(modifier = Modifier.size(PROGRESS_SIZE.dp), strokeWidth = 2.dp)
            } else {
                TextButton(onClick = onCheckNow) {
                    Text(stringResource(R.string.settings_updates_checkNow))
                }
            }
        },
        colors = groupRowColors(),
    )
}

@Composable
private fun lastCheckedText(state: UpdateUiState): String =
    state.lastCheckedAtEpochMs?.let { epoch ->
        stringResource(R.string.settings_updates_lastChecked, formatMoment(epoch))
    } ?: stringResource(R.string.settings_updates_neverChecked)

private fun formatMoment(epochMillis: Long): String =
    DateFormat.getDateTimeInstance(DateFormat.MEDIUM, DateFormat.SHORT).format(Date(epochMillis))

/** A one-line outcome of the check, with the action it makes possible. */
@Composable
internal fun StatusRow(
    text: String,
    icon: @Composable () -> Unit,
    modifier: Modifier = Modifier,
    tone: Color? = null,
    action: (@Composable () -> Unit)? = null,
) {
    SettingsGroup(modifier = modifier) {
        row {
            ListItem(
                headlineContent = {
                    Text(
                        text = text,
                        color = tone ?: MaterialTheme.colorScheme.onSurface,
                        style = MaterialTheme.typography.bodyMedium,
                    )
                },
                leadingContent = icon,
                trailingContent = action,
                colors = groupRowColors(),
            )
        }
    }
}

/** The release on offer, its notes, and wherever the install has got to. */
@Composable
private fun AvailableCard(
    release: UpdateRelease,
    install: UpdateInstallState,
    onInstall: (UpdateRelease) -> Unit,
    onLater: (UpdateRelease) -> Unit,
    onLaunchIntent: (android.content.Intent) -> Unit,
) {
    val links = LocalUriHandler.current
    Surface(
        shape = RoundedCornerShape(CARD_CORNER),
        color = MaterialTheme.colorScheme.surfaceContainerHighest,
        modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 8.dp),
    ) {
        Column(modifier = Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Text(
                    text = stringResource(R.string.settings_updates_available_version, release.version.toString()),
                    style = MaterialTheme.typography.titleSmall,
                )
                if (release.isPrerelease) Badge { Text(stringResource(R.string.settings_updates_available_betaBadge)) }
            }
            if (release.pageUrl.isNotEmpty()) {
                TextButton(onClick = { links.openUri(release.pageUrl) }) {
                    Text(stringResource(R.string.settings_updates_available_releaseNotes))
                }
            }
            InstallProgress(
                install = install,
                release = release,
                onInstall = onInstall,
                onLaunchIntent = onLaunchIntent,
            )
            if (install is UpdateInstallState.Idle || install is UpdateInstallState.NeedsPermission ||
                install is UpdateInstallState.Failed
            ) {
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    if (install is UpdateInstallState.Idle) {
                        Button(onClick = { onInstall(release) }) {
                            Text(stringResource(R.string.settings_updates_available_install))
                        }
                    }
                    TextButton(onClick = { onLater(release) }) {
                        Text(stringResource(R.string.settings_updates_available_later))
                    }
                }
            }
        }
    }
}

/**
 * What the install is doing: the bar while bytes arrive, the permission prompt
 * before the package installer can open, or the sentence that says why not.
 */
@Composable
private fun InstallProgress(
    install: UpdateInstallState,
    release: UpdateRelease,
    onInstall: (UpdateRelease) -> Unit,
    onLaunchIntent: (android.content.Intent) -> Unit,
) {
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        when (install) {
            UpdateInstallState.Idle -> Unit
            is UpdateInstallState.Downloading -> {
                val percent = downloadPercent(install.downloadedBytes, install.totalBytes)
                Text(
                    text = stringResource(R.string.settings_updates_downloading, percent ?: 0),
                    style = MaterialTheme.typography.bodySmall,
                )
                if (percent != null) {
                    LinearProgressIndicator(
                        progress = { percent / PERCENT },
                        modifier = Modifier.fillMaxWidth(),
                    )
                } else {
                    LinearProgressIndicator(modifier = Modifier.fillMaxWidth())
                }
            }

            is UpdateInstallState.Verifying -> Text(stringResource(R.string.settings_updates_installing))

            is UpdateInstallState.NeedsPermission -> {
                Text(
                    text = stringResource(R.string.settings_updates_unknownSources),
                    color = MaterialTheme.colorScheme.error,
                )
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    TextButton(onClick = { onLaunchIntent(install.settingsIntent) }) {
                        Text(stringResource(R.string.settings_updates_openSystemSettings))
                    }
                    TextButton(onClick = { onInstall(release) }) {
                        Text(stringResource(R.string.app_retry))
                    }
                }
            }

            is UpdateInstallState.ReadyToInstall -> Text(stringResource(R.string.settings_updates_installing))

            is UpdateInstallState.Failed -> {
                Text(
                    text = stringResource(install.failure.messageRes()),
                    color = MaterialTheme.colorScheme.error,
                )
                TextButton(onClick = { onInstall(release) }) {
                    Text(stringResource(R.string.app_retry))
                }
            }
        }
    }
}

/** The percentage of the APK that has arrived, or null when the size is unknown. */
internal fun downloadPercent(
    downloadedBytes: Long,
    totalBytes: Long?,
): Int? {
    if (totalBytes == null || totalBytes <= 0) return null
    return ((downloadedBytes * PERCENT_WHOLE) / totalBytes).toInt().coerceIn(0, PERCENT_WHOLE.toInt())
}

/** The sentence that says why a download or verification did not produce an installer. */
internal fun UpdateDownloadFailure.messageRes(): Int =
    when (this) {
        UpdateDownloadFailure.INTEGRITY, UpdateDownloadFailure.CHECKSUM ->
            R.string.settings_updates_verifyFailed

        UpdateDownloadFailure.INSECURE_URL, UpdateDownloadFailure.NETWORK, UpdateDownloadFailure.STORAGE ->
            R.string.settings_updates_downloadFailed
    }

private const val CARD_CORNER = 20
private const val PROGRESS_SIZE = 24
private const val PERCENT = 100f
private const val PERCENT_WHOLE = 100L
