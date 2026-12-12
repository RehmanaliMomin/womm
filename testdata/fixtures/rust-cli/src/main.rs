fn main() {
    let token = std::env::var("GITHUB_TOKEN").unwrap_or_default();
    println!("{}", token.len());
}
