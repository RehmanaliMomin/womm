plugins { java }
java {
    toolchain {
        languageVersion = JavaLanguageVersion.of(17)
    }
}
dependencies {
    implementation("org.springframework.kafka:spring-kafka:3.1.0")
}
