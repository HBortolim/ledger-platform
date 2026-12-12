package com.ledger.wallet.api.filter;

import com.ledger.wallet.domain.model.AuthenticatedUser;
import com.ledger.wallet.infrastructure.security.JwtTokenParser;
import io.jsonwebtoken.JwtException;
import jakarta.servlet.FilterChain;
import jakarta.servlet.ServletException;
import jakarta.servlet.http.HttpServletRequest;
import jakarta.servlet.http.HttpServletResponse;
import java.io.IOException;
import java.util.List;
import java.util.Set;
import org.springframework.security.authentication.UsernamePasswordAuthenticationToken;
import org.springframework.security.core.GrantedAuthority;
import org.springframework.security.core.authority.SimpleGrantedAuthority;
import org.springframework.security.core.context.SecurityContextHolder;
import org.springframework.security.web.authentication.WebAuthenticationDetailsSource;
import org.springframework.stereotype.Component;
import org.springframework.web.filter.OncePerRequestFilter;

@Component
public class JwtAuthFilter extends OncePerRequestFilter {

    private static final String BEARER_PREFIX = "Bearer ";
    public static final String AUTHORIZATION_HEADER = "Authorization";

    // Otherwise the sendError() forward is denied and replaces the original 401/403 with an empty 403.
    public static final Set<String> PUBLIC_PATHS =
            Set.of("/health/live", "/health/ready", "/metrics", "/actuator/prometheus", "/error", "/auth/login");

    private static final WebAuthenticationDetailsSource DETAILS_SOURCE = new WebAuthenticationDetailsSource();

    private final JwtTokenParser jwtTokenParser;

    public JwtAuthFilter(JwtTokenParser jwtTokenParser) {
        this.jwtTokenParser = jwtTokenParser;
    }

    private static List<GrantedAuthority> authorities(AuthenticatedUser user) {
        return user.role() != null
                ? List.of(new SimpleGrantedAuthority("ROLE_" + user.role().toUpperCase()))
                : List.of();
    }

    @Override
    protected boolean shouldNotFilter(HttpServletRequest request) {
        return PUBLIC_PATHS.contains(request.getRequestURI());
    }

    @Override
    protected void doFilterInternal(HttpServletRequest request, HttpServletResponse response, FilterChain chain)
            throws ServletException, IOException {
        String authHeader = request.getHeader(AUTHORIZATION_HEADER);
        if (authHeader == null || !authHeader.startsWith(BEARER_PREFIX)) {
            response.sendError(HttpServletResponse.SC_UNAUTHORIZED, "Missing or invalid Authorization header");
            return;
        }

        String token = authHeader.substring(BEARER_PREFIX.length());
        try {
            AuthenticatedUser user = jwtTokenParser.parse(token);
            var auth = new UsernamePasswordAuthenticationToken(user, null, authorities(user));
            auth.setDetails(DETAILS_SOURCE.buildDetails(request));
            SecurityContextHolder.getContext().setAuthentication(auth);
            chain.doFilter(request, response);
        } catch (JwtException _) {
            response.sendError(HttpServletResponse.SC_UNAUTHORIZED, "Invalid or expired token");
        }
    }
}
