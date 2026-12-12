import os

SECRET_KEY = os.environ["SECRET_KEY"]
DATABASE_URL = os.getenv("DATABASE_URL", "postgresql://localhost:5432/app")
BROKER = os.environ.get("CELERY_BROKER_URL", "amqp://guest@localhost:5672//")
SENTRY_DSN = os.environ["SENTRY_DSN"]
