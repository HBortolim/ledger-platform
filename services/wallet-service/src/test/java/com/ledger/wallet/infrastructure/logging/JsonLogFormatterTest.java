package com.ledger.wallet.infrastructure.logging;

import static org.assertj.core.api.Assertions.assertThat;

import ch.qos.logback.classic.Level;
import ch.qos.logback.classic.Logger;
import ch.qos.logback.classic.LoggerContext;
import ch.qos.logback.classic.spi.LoggingEvent;
import java.util.Map;
import org.junit.jupiter.api.Test;
import org.springframework.boot.json.JsonParserFactory;

class JsonLogFormatterTest {

    private final JsonLogFormatter formatter = new JsonLogFormatter();

    @Test
    void escapesQuotesAndLineBreaksIntoOneRecord() {
        String message = "schema \"wallet_db\"\nsecond line\\";

        String line = formatter.format(event(message, null, Map.of()));

        assertThat(line).endsWith("\n");
        assertThat(line.stripTrailing()).doesNotContain("\n");
        assertThat(parse(line)).containsEntry("msg", message);
    }

    @Test
    void keepsTheFieldsTheSpecRequires() {
        String line = formatter.format(event("hello", null, Map.of("traceId", "abc", "spanId", "def")));

        assertThat(parse(line))
                .containsOnlyKeys("timestamp", "level", "service", "trace_id", "span_id", "msg")
                .containsEntry("level", "WARN")
                .containsEntry("service", "wallet-service")
                .containsEntry("trace_id", "abc")
                .containsEntry("span_id", "def");
        assertThat((String) parse(line).get("timestamp")).matches("\\d{4}-\\d{2}-\\d{2} \\d{2}:\\d{2}:\\d{2}\\.\\d{3}");
    }

    @Test
    void putsTheStackTraceInsideTheRecord() {
        String line = formatter.format(event("boom", new IllegalStateException("bad \"state\""), Map.of()));

        assertThat(line.stripTrailing()).doesNotContain("\n");
        assertThat((String) parse(line).get("exception"))
                .contains("IllegalStateException: bad \"state\"")
                .contains("JsonLogFormatterTest");
    }

    private static Map<String, Object> parse(String line) {
        return JsonParserFactory.getJsonParser().parseMap(line);
    }

    private static LoggingEvent event(String message, Throwable error, Map<String, String> mdc) {
        Logger logger = new LoggerContext().getLogger("test");
        LoggingEvent event = new LoggingEvent("test", logger, Level.WARN, message, error, null);
        event.setMDCPropertyMap(mdc);
        return event;
    }
}
