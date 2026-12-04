package ru.tinyops.turboist.nativeapp.updates.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.SystemUpdate
import androidx.compose.material3.Badge
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import ru.tinyops.turboist.nativeapp.R
import ru.tinyops.turboist.nativeapp.updates.UpdateCallbacks
import ru.tinyops.turboist.nativeapp.updates.UpdateInstallState
import ru.tinyops.turboist.nativeapp.updates.UpdateSettingsViewModel
import ru.tinyops.turboist.nativeapp.updates.UpdateUiState

/**
 * The strip under the top bar that says a release is waiting.
 *
 * It is drawn by the shell rather than by a screen, so it follows the user
 * between destinations and disappears from the screen that already offers the
 * same release in full. It also owns the one place an install handoff is
 * launched: being always composed while the app is open means the package
 * installer opens once, whichever surface started the download.
 */
@Composable
internal fun UpdateBanner(
    modifier: Modifier = Modifier,
    visible: Boolean = true,
    viewModel: UpdateSettingsViewModel = hiltViewModel(),
) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    val context = LocalContext.current
    UpdateBanner(
        state = state,
        callbacks =
            UpdateCallbacks(
                onInstall = viewModel::install,
                onLater = viewModel::dismiss,
                onLaunchIntent = { intent -> context.startActivity(intent) },
            ),
        visible = visible,
        modifier = modifier,
    )
}

/** The same strip, from a state the caller holds. */
@Composable
internal fun UpdateBanner(
    state: UpdateUiState,
    callbacks: UpdateCallbacks,
    modifier: Modifier = Modifier,
    visible: Boolean = true,
) {
    if (!state.enabled) return
    // The launch happens before the visibility check so the settings screen,
    // which hides this strip, still finishes the handoff the user started there.
    LaunchedEffect(state.install) {
        val install = state.install
        if (install is UpdateInstallState.ReadyToInstall) callbacks.onLaunchIntent(install.installIntent)
    }
    val release = state.available
    if (!visible || release == null) return
    val links = LocalUriHandler.current

    Surface(
        color = MaterialTheme.colorScheme.surfaceContainerHigh,
        modifier = modifier.fillMaxWidth(),
    ) {
        Column(modifier = Modifier.padding(start = 16.dp, end = 8.dp, top = 8.dp, bottom = 4.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Icon(
                    imageVector = Icons.Outlined.SystemUpdate,
                    contentDescription = null,
                    modifier = Modifier.size(20.dp),
                )
                Spacer(Modifier.width(8.dp))
                Column(modifier = Modifier.weight(1f)) {
                    Text(
                        text = stringResource(R.string.updates_banner_title),
                        style = MaterialTheme.typography.titleSmall,
                    )
                    Text(
                        text = stringResource(R.string.updates_banner_version, release.version.toString()),
                        style = MaterialTheme.typography.bodySmall,
                    )
                }
                if (release.isPrerelease) Badge { Text(stringResource(R.string.updates_banner_betaBadge)) }
            }
            BannerStatus(install = state.install)
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.End,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                if (release.pageUrl.isNotEmpty()) {
                    TextButton(onClick = { links.openUri(release.pageUrl) }) {
                        Text(stringResource(R.string.updates_banner_releaseNotes))
                    }
                }
                when (val install = state.install) {
                    UpdateInstallState.Idle ->
                        TextButton(onClick = { callbacks.onInstall(release) }) {
                            Text(stringResource(R.string.updates_banner_install))
                        }

                    is UpdateInstallState.NeedsPermission -> {
                        TextButton(onClick = { callbacks.onLaunchIntent(install.settingsIntent) }) {
                            Text(stringResource(R.string.settings_updates_openSystemSettings))
                        }
                        TextButton(onClick = { callbacks.onInstall(release) }) {
                            Text(stringResource(R.string.app_retry))
                        }
                    }

                    is UpdateInstallState.Failed ->
                        TextButton(onClick = { callbacks.onInstall(release) }) {
                            Text(stringResource(R.string.app_retry))
                        }

                    else -> Unit
                }
                if (state.install is UpdateInstallState.Idle ||
                    state.install is UpdateInstallState.NeedsPermission ||
                    state.install is UpdateInstallState.Failed
                ) {
                    TextButton(onClick = { callbacks.onLater(release) }) {
                        Text(stringResource(R.string.updates_banner_dismiss))
                    }
                }
            }
        }
    }
}

/** The line under the version: progress while it downloads, or why it stopped. */
@Composable
private fun BannerStatus(install: UpdateInstallState) {
    when (install) {
        is UpdateInstallState.Downloading -> {
            val percent = downloadPercent(install.downloadedBytes, install.totalBytes)
            Column(modifier = Modifier.fillMaxWidth().padding(vertical = 4.dp)) {
                Text(
                    text = stringResource(R.string.settings_updates_downloading, percent ?: 0),
                    style = MaterialTheme.typography.bodySmall,
                )
                if (percent != null) {
                    LinearProgressIndicator(progress = { percent / PERCENT }, modifier = Modifier.fillMaxWidth())
                } else {
                    LinearProgressIndicator(modifier = Modifier.fillMaxWidth())
                }
            }
        }

        is UpdateInstallState.Verifying, is UpdateInstallState.ReadyToInstall ->
            Text(
                text = stringResource(R.string.settings_updates_installing),
                style = MaterialTheme.typography.bodySmall,
                modifier = Modifier.padding(vertical = 4.dp),
            )

        is UpdateInstallState.NeedsPermission ->
            Text(
                text = stringResource(R.string.settings_updates_unknownSources),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.error,
                modifier = Modifier.padding(vertical = 4.dp),
            )

        is UpdateInstallState.Failed ->
            Text(
                text = stringResource(install.failure.messageRes()),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.error,
                modifier = Modifier.padding(vertical = 4.dp),
            )

        UpdateInstallState.Idle -> Unit
    }
}

private const val PERCENT = 100f
