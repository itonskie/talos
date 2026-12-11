# Talos brain image. Standard library only for now, so no pip install step.
FROM python:3.12-slim
WORKDIR /app
COPY *.py /app/
# -u: unbuffered output, so `docker compose logs` shows prints immediately.
CMD ["python", "-u", "app.py"]
