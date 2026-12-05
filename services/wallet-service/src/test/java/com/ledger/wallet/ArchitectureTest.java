package com.ledger.wallet;

import static com.tngtech.archunit.base.DescribedPredicate.not;
import static com.tngtech.archunit.core.domain.JavaClass.Predicates.resideInAPackage;
import static com.tngtech.archunit.lang.syntax.ArchRuleDefinition.classes;
import static com.tngtech.archunit.lang.syntax.ArchRuleDefinition.noClasses;
import static com.tngtech.archunit.library.Architectures.layeredArchitecture;
import static com.tngtech.archunit.library.dependencies.SlicesRuleDefinition.slices;
import static com.tngtech.archunit.library.freeze.FreezingArchRule.freeze;

import com.tngtech.archunit.core.importer.ImportOption;
import com.tngtech.archunit.junit.AnalyzeClasses;
import com.tngtech.archunit.junit.ArchTest;
import com.tngtech.archunit.lang.ArchRule;
import org.springframework.stereotype.Repository;
import org.springframework.web.bind.annotation.RestController;

/**
 * Architecture rules for the wallet service (ports and adapters).
 *
 * <ul>
 *   <li>{@code domain}: pure model, no framework and no other layer.</li>
 *   <li>{@code application}: use cases plus the ports they need ({@code WalletRepository}, ...).</li>
 *   <li>{@code api}: driving adapter (HTTP).</li>
 *   <li>{@code infrastructure}: driven adapters (JDBC, ledger and projection clients, security).</li>
 *   <li>{@code infrastructure.config}: Spring wiring; the composition root, so it may see every layer.</li>
 * </ul>
 *
 * <p>Rules wrapped in {@code freeze(...)} record today's known violations in
 * {@code src/test/resources/archunit_store} and fail only on new ones. When a violation is fixed,
 * ArchUnit drops it from the store on the next run; commit the updated store.
 */
@AnalyzeClasses(packages = "com.ledger.wallet", importOptions = ImportOption.DoNotIncludeTests.class)
class ArchitectureTest {

    private static final String DOMAIN = "com.ledger.wallet.domain..";
    private static final String APPLICATION = "com.ledger.wallet.application..";
    private static final String API = "com.ledger.wallet.api..";
    private static final String INFRASTRUCTURE = "com.ledger.wallet.infrastructure..";
    private static final String CONFIG = "com.ledger.wallet.infrastructure.config..";

    // --- Layers -------------------------------------------------------------------------------

    @ArchTest
    static final ArchRule layers_respect_ports_and_adapters = freeze(layeredArchitecture()
            .consideringOnlyDependenciesInLayers()
            .layer("Domain")
            .definedBy(DOMAIN)
            .layer("Application")
            .definedBy(APPLICATION)
            .layer("Api")
            .definedBy(API)
            .layer("Infrastructure")
            .definedBy(resideInAPackage(INFRASTRUCTURE).and(not(resideInAPackage(CONFIG))))
            .layer("Config")
            .definedBy(CONFIG)
            .whereLayer("Config")
            .mayNotBeAccessedByAnyLayer()
            .whereLayer("Api")
            .mayOnlyBeAccessedByLayers("Config")
            .whereLayer("Infrastructure")
            .mayOnlyBeAccessedByLayers("Config")
            .whereLayer("Application")
            .mayOnlyBeAccessedByLayers("Api", "Infrastructure", "Config")
            .whereLayer("Domain")
            .mayOnlyBeAccessedByLayers("Application", "Api", "Infrastructure", "Config"));

    @ArchTest
    static final ArchRule domain_is_framework_free = noClasses()
            .that()
            .resideInAPackage(DOMAIN)
            .should()
            .dependOnClassesThat()
            .resideInAnyPackage(
                    "org.springframework..",
                    "jakarta.persistence..",
                    "jakarta.servlet..",
                    "com.fasterxml.jackson..",
                    "tools.jackson..",
                    "java.sql..",
                    "javax.sql..")
            .because("the domain model must not know about frameworks, HTTP, JSON or the database");

    @ArchTest
    static final ArchRule application_does_not_speak_http_or_sql = noClasses()
            .that()
            .resideInAPackage(APPLICATION)
            .should()
            .dependOnClassesThat()
            .resideInAnyPackage(
                    "org.springframework.web..",
                    "org.springframework.http..",
                    "org.springframework.jdbc..",
                    "jakarta.servlet..",
                    "java.sql..")
            .because("use cases reach HTTP and the database only through ports");

    @ArchTest
    static final ArchRule top_level_packages_are_free_of_cycles =
            freeze(slices().matching("com.ledger.wallet.(*)..").should().beFreeOfCycles());

    // --- Adapters -----------------------------------------------------------------------------

    @ArchTest
    static final ArchRule only_infrastructure_uses_jdbc = noClasses()
            .that()
            .resideOutsideOfPackage(INFRASTRUCTURE)
            // HealthController pings the DataSource for readiness, like the Go services' /ready probe.
            .and()
            .doNotHaveFullyQualifiedName("com.ledger.wallet.api.controller.HealthController")
            .should()
            .dependOnClassesThat()
            .resideInAnyPackage("org.springframework.jdbc..", "java.sql..")
            .because("JDBC is a driven adapter concern");

    @ArchTest
    static final ArchRule controllers_do_not_reach_persistence = noClasses()
            .that()
            .resideInAPackage(API)
            .should()
            .dependOnClassesThat()
            .resideInAPackage("com.ledger.wallet.infrastructure.persistence..")
            .because("controllers go through use cases");

    // --- Naming and placement -----------------------------------------------------------------

    @ArchTest
    static final ArchRule rest_controllers_live_in_api_controller = classes()
            .that()
            .areAnnotatedWith(RestController.class)
            .should()
            .resideInAPackage("com.ledger.wallet.api.controller..")
            .andShould()
            .haveSimpleNameEndingWith("Controller");

    @ArchTest
    static final ArchRule use_cases_live_in_application_usecase = classes()
            .that()
            .haveSimpleNameEndingWith("UseCase")
            .should()
            .resideInAPackage("com.ledger.wallet.application.usecase..");

    @ArchTest
    static final ArchRule repository_adapters_live_in_persistence = classes()
            .that()
            .areAnnotatedWith(Repository.class)
            .should()
            .resideInAPackage("com.ledger.wallet.infrastructure.persistence..")
            .andShould()
            .haveSimpleNameEndingWith("JdbcRepository");
}
