package com.ledger.wallet.api.controller;

import com.ledger.wallet.api.dto.CardDetailsResponse;
import com.ledger.wallet.api.dto.CardResponse;
import com.ledger.wallet.api.dto.MerchantResponse;
import com.ledger.wallet.application.usecase.CreateCardUseCase;
import com.ledger.wallet.application.usecase.GetCardUseCase;
import com.ledger.wallet.application.usecase.ListMerchantsUseCase;
import com.ledger.wallet.domain.model.AuthenticatedUser;
import java.util.List;
import java.util.UUID;
import org.springframework.http.ResponseEntity;
import org.springframework.security.core.annotation.AuthenticationPrincipal;
import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.PathVariable;
import org.springframework.web.bind.annotation.PostMapping;
import org.springframework.web.bind.annotation.RestController;

@RestController
public class CardController {

    private final CreateCardUseCase createCardUseCase;
    private final GetCardUseCase getCardUseCase;
    private final ListMerchantsUseCase listMerchantsUseCase;

    public CardController(
            CreateCardUseCase createCardUseCase,
            GetCardUseCase getCardUseCase,
            ListMerchantsUseCase listMerchantsUseCase) {
        this.createCardUseCase = createCardUseCase;
        this.getCardUseCase = getCardUseCase;
        this.listMerchantsUseCase = listMerchantsUseCase;
    }

    /** 201 for a new card; 200 with the same card when the user already has one. */
    @PostMapping("/cards")
    public ResponseEntity<CardResponse> createCard(@AuthenticationPrincipal AuthenticatedUser principal) {
        CreateCardUseCase.Result result = createCardUseCase.execute(principal);
        CardResponse body = CardResponse.from(result.card());
        return result.created()
                ? ResponseEntity.status(201)
                        .header("Location", "/cards/" + body.cardId())
                        .body(body)
                : ResponseEntity.ok(body);
    }

    @GetMapping("/cards/{cardId}")
    public ResponseEntity<CardDetailsResponse> getCard(
            @PathVariable UUID cardId, @AuthenticationPrincipal AuthenticatedUser principal) {
        return ResponseEntity.ok(CardDetailsResponse.from(getCardUseCase.execute(cardId, principal)));
    }

    @GetMapping("/merchants")
    public List<MerchantResponse> merchants() {
        return listMerchantsUseCase.execute().stream()
                .map(MerchantResponse::from)
                .toList();
    }
}
