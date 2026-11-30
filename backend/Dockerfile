# FastAPI AI service (Python 3.12). Internal, behind the Go gateway on :8081.
# Config comes from environment (see compose.yml / deploy/k8s).
FROM python:3.12-slim

ENV PYTHONDONTWRITEBYTECODE=1 \
    PYTHONUNBUFFERED=1

WORKDIR /app

# Install deps first so the layer caches across code changes. psycopg[binary]
# ships its own libpq, so the slim image needs no system packages.
COPY requirements.txt .
RUN pip install --no-cache-dir -r requirements.txt

COPY app ./app

# Run unprivileged; the service writes nothing to disk.
RUN useradd --system --uid 10001 --no-create-home app
USER 10001

EXPOSE 8081
CMD ["uvicorn", "app.main:app", "--host", "0.0.0.0", "--port", "8081"]
