package ru.tinyops.turboist.nativeapp.weeklock

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.flow.map
import ru.tinyops.turboist.core.sync.write.SettingsWriteRepo
import ru.tinyops.turboist.nativeapp.settings.SettingsRepository
import ru.tinyops.turboist.nativeapp.tasks.DayClock
import javax.inject.Inject

/** The Week lock control's state, held across recompositions of the top bar and screens. */
@HiltViewModel
class WeekLockViewModel
    @Inject
    constructor(
        settings: SettingsRepository,
        clock: DayClock,
        writes: SettingsWriteRepo,
    ) : ViewModel() {
        val presenter: WeekLockPresenter =
            WeekLockPresenter(
                scope = viewModelScope,
                weekLockEnabled = settings.observeUserSettings().map { it.weekLockEnabled },
                lockUntil = settings.observeUserSettings().map { it.weekLockUntil },
                now = clock.ticks(),
                lockWeek = { writes.lockWeek() },
            )
    }
