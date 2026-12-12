package acme;
public class App {
  public static void main(String[] a) {
    System.out.println(System.getenv("KAFKA_BOOTSTRAP_SERVERS"));
  }
}
