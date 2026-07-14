# Recorded question set — for offline replay

Put **one WAV per question** here, then run `make baseline` from `cloud/`.

The replay harness pushes each file through the exact same pipeline the robot uses
(Whisper → LLM), 5 times each, and prints the transcript, the answer, and latency
(median + p95). No robot, no wake word — so the numbers are repeatable.

## Format
- **16-bit mono PCM WAV**, 16 kHz or 48 kHz (44.1 kHz is rejected — re-export).
- Name each file by its question id so the report is readable, e.g. `know-capital.wav`.

## The 8 locked questions (from `../questions.json`)
| file                | say                                        |
|---------------------|--------------------------------------------|
| `cmd-time.wav`      | "Hey Vector, what time is it?"             |
| `cmd-timer.wav`     | "Hey Vector, set a timer for one minute."  |
| `cmd-weather.wav`   | "Hey Vector, what's the weather?"          |
| `cmd-battery.wav`   | "Hey Vector, how is your battery?"         |
| `know-tall.wav`     | "Hey Vector, how tall is the Eiffel Tower?"|
| `know-capital.wav`  | "Hey Vector, what's the capital of Japan?" |
| `know-math.wav`     | "Hey Vector, what's seven times eight?"    |
| `know-who.wav`      | "Hey Vector, who wrote Romeo and Juliet?"  |

## How to record

**Option A — capture from the robot (most realistic).**
Run `make run`, ask a question. Talos saves what it heard to `cloud/audio/utterance-NNN.wav`
(already 48 kHz mono). Copy the good one here under the right name:
```
cp ../../cloud/audio/utterance-001.wav know-capital.wav
```
You only need **one** good capture per question — the harness handles the repeats.

**Option B — record on the Mac.**
Record each line, then convert to 16 kHz mono 16-bit:
```
afconvert -f WAVE -d LEI16@16000 -c 1 input.m4a know-capital.wav
```
