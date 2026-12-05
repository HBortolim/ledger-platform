package com.ledger.wallet.infrastructure.projection;

import com.ledger.wallet.infrastructure.projection.dto.RebuildResult;
import java.util.UUID;
import org.springframework.stereotype.Component;
import org.springframework.web.client.ResourceAccessException;
import org.springframework.web.client.RestClient;

@Component
public class ProjectionClient {

    private final RestClient restClient;

    public ProjectionClient(RestClient projectionRestClient) {
        this.restClient = projectionRestClient;
    }

    public RebuildResult rebuild(UUID walletId) {

        try {
            return restClient
                    .post()
                    .uri("/admin/projections/{walletId}/rebuild", walletId)
                    .exchange((request, response) -> {
                        int status = response.getStatusCode().value();
                        if (status == 200) {
                            return response.bodyTo(RebuildResult.class);
                        }
                        // The walletId is already validated, so even a 400 is a contract mismatch.
                        throw new ProjectionUnavailableException("Error rebuilding wallet");
                    });
        } catch (ResourceAccessException e) {
            throw new ProjectionUnavailableException("Error rebuilding wallet", e);
        }
    }
}
