package com.ledger.wallet.api.controller;

import com.ledger.wallet.api.dto.LoginRequest;
import com.ledger.wallet.api.dto.LoginResponse;
import com.ledger.wallet.application.usecase.LoginUseCase;
import jakarta.validation.Valid;
import org.springframework.http.ResponseEntity;
import org.springframework.web.bind.annotation.PostMapping;
import org.springframework.web.bind.annotation.RequestBody;
import org.springframework.web.bind.annotation.RequestMapping;
import org.springframework.web.bind.annotation.RestController;

@RestController
@RequestMapping("/auth")
public class AuthController {

    private final LoginUseCase loginUseCase;

    public AuthController(LoginUseCase loginUseCase) {
        this.loginUseCase = loginUseCase;
    }

    @PostMapping("/login")
    public ResponseEntity<LoginResponse> login(@Valid @RequestBody LoginRequest request) {
        LoginUseCase.Result result = loginUseCase.execute(request.email(), request.password());
        return ResponseEntity.ok(new LoginResponse(result.token(), result.expiresInSeconds()));
    }
}
