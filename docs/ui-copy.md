# UI Copy — OSINT Case Manager Web UI (v1)

> Source: Marketing draft by Mara (Artifact Studio), accepted by Nora (Orchestrator).
> Language: German (de-DE) with technical values in en-US where noted.

---

## 1. Landing Page

**Tagline (empfohlen):**
> *Fälle verfolgen. Spuren vernetzen. Erkenntnisse festhalten.*

**Beschreibung:**
> *OSINT Case Manager hilft dir, Recherchen strukturiert aufzubauen: Cases anlegen, Issues tracken und Chat-Ergebnisse direkt im Kontext des Falls speichern — alles lokal, alles nachvollziehbar.*

---

## 2. Empty-State-Meldungen

| Kontext | Meldung |
|---------|---------|
| Keine Cases vorhanden | **Noch keine Fälle angelegt.**<br>Starte deine erste Recherche mit dem Button **„Neuer Fall“**. |
| Keine Issues in einem Case | **Dieser Fall hat noch keine Issues.**<br>Lege ein Issue an, um einen konkreten Arbeitsschritt oder eine Erkenntnis zu dokumentieren. |
| Keine Chat-Nachrichten | **Der Chat ist noch leer.**<br>Sobald ein Agent antwortet, erscheinen hier die Nachrichten. |
| Archivierte Cases (leer) | **Keine archivierten Fälle vorhanden.** |

---

## 3. Navigation-Labels

| Intern | Nutzerfacing | Begründung |
|--------|------------|------------|
| Cases | **Fälle** | Verständlicher als „Cases“ im Deutschen; klar im OSINT-Kontext. |
| Issues | **Issues** | Beibehalten. „Aufgaben“ oder „Erkenntnisse“ wären zu eng. |
| Chat | **Chat** | Eindeutig. |
| New Case | **Neuer Fall** | Aktiv formuliert, kurz. |
| Create Issue | **Issue anlegen** | Konsistent mit „anlegen“. |
| Archive | **Archivieren** | Verb, keine Abkürzung. |
| Edit | **Bearbeiten** | Standard-UI-Sprache. |

---

## 4. Button-Labels

| Aktion | Primär-Label | Alternativ |
|--------|-------------|------------|
| Case erstellen | **Fall anlegen** | Speichern |
| Issue erstellen | **Issue anlegen** | Speichern |
| Bearbeitung speichern | **Änderungen speichern** | Speichern |
| Case archivieren | **Fall archivieren** | Archivieren |
| Issue archivieren | **Issue archivieren** | Archivieren |
| Abbrechen | **Abbrechen** | — |
| Löschen | **Löschen** | — |
| Zurück zur Übersicht | **Zurück zu den Fällen** | ← Fälle |

---

## 5. Tooltip / Hilfetexte

### Case-Status

| Status (technisch) | Tooltip |
|--------------------|---------|
| `open` | *Fall ist aktiv und wird bearbeitet.* |
| `in_progress` | *Es laufen aktive Recherche-Schritte zu diesem Fall.* |
| `done` | *Alle geplanten Arbeitsschritte abgeschlossen.* |
| `archived` | *Fall ist geschlossen und archiviert. Keine weiteren Änderungen vorgesehen.* |

### Issue-Priorität

| Priorität (technisch) | Tooltip |
|-----------------------|---------|
| `high` | *Dringend: Blockiert den Fallfortschritt oder hat hohe Relevanz.* |
| `medium` | *Wichtig, aber nicht blockierend.* |
| `low` | *Optional oder kann zurückgestellt werden.* |

---

## 6. Formular-Labels

### Case-Formular

- Titel → **Titel des Falls**
- Beschreibung → **Kurzbeschreibung / Kontext**
- Status → **Status**
- Priorität → **Priorität**
- Erstellt am → **Erstellt am**

### Issue-Formular

- Titel → **Titel des Issues**
- Beschreibung → **Beschreibung / Arbeitsauftrag**
- Zugewiesen an → **Zuständig (optional)**

---

## 7. Chat-Panel

- Überschrift: **Agent-Chat**
- Placeholder (Input, falls v2): **Nachricht an den Agent…**
- Status verbunden: **Verbunden**
- Status getrennt: **Verbindung unterbrochen — Seite neu laden, um wieder zu verbinden.**

---

## 8. Offene Entscheidung

**Status-/Prioritäts-Übersetzung:**
- Vorschlag: Technische Werte (`open`, `high`, etc.) im Hintergrund belassen, in der UI übersetzt anzeigen (siehe Tooltip-Tabelle oben).
- Falls englische Begriffe bevorzugt werden, Tooltips entsprechend anpassen.
