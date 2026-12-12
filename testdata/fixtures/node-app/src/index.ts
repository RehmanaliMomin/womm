import { Pool } from "pg";
import Redis from "ioredis";

const pool = new Pool({ connectionString: process.env.DATABASE_URL });
const redis = new Redis(process.env.REDIS_URL ?? "redis://localhost:6379");
const stripeKey = process.env.STRIPE_SECRET_KEY;
const { SENTRY_DSN, LOG_LEVEL } = process.env;

export function main() {
  if (process.env.NODE_ENV === "production") {
    console.log("prod", stripeKey, SENTRY_DSN, LOG_LEVEL);
  }
  return { pool, redis };
}
