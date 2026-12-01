package ru.tinyops.turboist.core.network.api

import retrofit2.http.Body
import retrofit2.http.POST
import ru.tinyops.turboist.core.network.dto.RefreshRequest
import ru.tinyops.turboist.core.network.dto.SessionDto

/**
 * Rotating the session.
 *
 * It sits apart from [AuthApi] for one reason: this call is made from inside the
 * auth interceptor, while the rejected requests that triggered the rotation are
 * still in flight and holding slots in the main client's dispatcher. Sharing
 * that dispatcher would queue the refresh behind the very calls waiting for it,
 * so it is reached through a client of its own.
 */
interface SessionRenewApi {
    /**
     * Rotates the session. The old refresh token dies with the call, so the
     * replacement has to be stored before anything else uses the session.
     */
    @POST("auth/refresh")
    suspend fun refresh(
        @Body body: RefreshRequest,
    ): SessionDto
}
