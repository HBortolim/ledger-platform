package com.ledger.wallet.infrastructure.logging;

import ch.qos.logback.classic.spi.ILoggingEvent;
import ch.qos.logback.classic.spi.ThrowableProxyUtil;
import java.time.ZoneId;
import java.time.format.DateTimeFormatter;
import org.springframework.boot.json.JsonWriter;
import org.springframework.boot.logging.structured.StructuredLogFormatter;

/**
 * One escaped JSON object per log record, with the fields NFR-OBS-1 names. Spring's built-in formats name those fields
 * differently.
 */
public class JsonLogFormatter implements StructuredLogFormatter<ILoggingEvent> {

    private static final DateTimeFormatter TIMESTAMP =
            DateTimeFormatter.ofPattern("yyyy-MM-dd HH:mm:ss.SSS").withZone(ZoneId.systemDefault());

    private final JsonWriter<ILoggingEvent> writer = JsonWriter.<ILoggingEvent>of(members -> {
                members.add("timestamp", event -> TIMESTAMP.format(event.getInstant()));
                members.add("level", event -> event.getLevel().toString());
                members.add("service", "wallet-service");
                members.add("trace_id", event -> event.getMDCPropertyMap().getOrDefault("traceId", ""));
                members.add("span_id", event -> event.getMDCPropertyMap().getOrDefault("spanId", ""));
                members.add("msg", ILoggingEvent::getFormattedMessage);
                members.add("exception", JsonLogFormatter::stackTrace).whenNotNull();
            })
            .withNewLineAtEnd();

    @Override
    public String format(ILoggingEvent event) {
        return writer.writeToString(event);
    }

    private static String stackTrace(ILoggingEvent event) {
        return event.getThrowableProxy() == null ? null : ThrowableProxyUtil.asString(event.getThrowableProxy());
    }
}
