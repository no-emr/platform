# Examples: clinical notes

## Example 3.A

**Input (Clinical Note):**
```
OFFICE VISIT NOTE
Date: 01/03/2026
Provider: Dr. Maria Garcia, MD

CHIEF COMPLAINT: Follow-up for diabetes and hypertension

HISTORY OF PRESENT ILLNESS:
62-year-old male with history of Type 2 diabetes mellitus (diagnosed 2018) and 
hypertension presents for routine follow-up. Patient reports good compliance with 
medications. Denies chest pain, shortness of breath, or palpitations. Reports 
occasional mild headaches, usually in the morning, resolving with acetaminophen.
Blood sugars have been running 120-150 fasting per home monitoring.

PAST MEDICAL HISTORY:
1. Type 2 diabetes mellitus
2. Hypertension
3. Hyperlipidemia
4. s/p appendectomy 1995

FAMILY HISTORY: Father with CAD, MI at age 58. Mother with Type 2 diabetes.

CURRENT MEDICATIONS:
1. Metformin 1000mg BID
2. Lisinopril 20mg daily
3. Atorvastatin 40mg daily
4. Aspirin 81mg daily

ALLERGIES: Penicillin (rash)

VITAL SIGNS:
BP: 138/84 mmHg
HR: 72 bpm
Weight: 198 lbs
BMI: 29.2

PHYSICAL EXAM:
General: Well-appearing, no acute distress
HEENT: Normocephalic, PERRLA
Cardiac: Regular rate and rhythm, no murmurs
Lungs: Clear to auscultation bilaterally
Extremities: No edema, pulses intact

LABS (from 12/28/2025):
HbA1c: 7.4% (goal <7.0)
Creatinine: 1.1 mg/dL (0.7-1.3)
eGFR: 72 mL/min
Fasting glucose: 142 mg/dL
LDL: 98 mg/dL
HDL: 42 mg/dL

ASSESSMENT:
1. Type 2 diabetes - suboptimally controlled, A1c 7.4%
2. Hypertension - borderline controlled, BP 138/84
3. Hyperlipidemia - at goal on current statin

PLAN:
1. Increase Metformin to 1000mg TID with meals
2. Continue current antihypertensive, recheck BP in 4 weeks
3. Continue Atorvastatin
4. Discussed diet and exercise
5. Return in 3 months, repeat A1c
```

**Output:**
```json
{
  "extraction_id": "note-2026-01-03-garcia-001",
  "source_type": "clinical_note",
  "extraction_timestamp": "2026-01-03T14:00:00Z",
  "facts": [
    {
      "id": "acn_enc_001",
      "fact_type": "FACT_ENCOUNTER",
      "raw_name": "Office visit for diabetes and hypertension follow-up",
      "assertion": "present",
      "data": {
        "encounter_type": "office_visit",
        "date": "2026-01-03",
        "provider": "Dr. Maria Garcia, MD",
        "reason": "Follow-up for diabetes and hypertension"
      },
      "tags": [
        "FACT_ENCOUNTER",
        "EVENT_OFFICE_VISIT",
        "ORGAN_ENDOCRINE",
        "ORGAN_CARDIAC",
        "ASSERT_PRESENT",
        "TEMP_CURRENT"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_cond_001",
      "fact_type": "FACT_CONDITION",
      "raw_name": "Type 2 diabetes mellitus (diagnosed 2018)",
      "assertion": "present",
      "status": "active",
      "data": {
        "condition_raw": "Type 2 diabetes mellitus",
        "onset_date": "2018",
        "status": "active",
        "control": "suboptimal"
      },
      "tags": [
        "FACT_CONDITION",
        "COND_DIABETES_TYPE2",
        "ORGAN_ENDOCRINE",
        "ASSERT_PRESENT",
        "TEMP_CHRONIC"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_cond_002",
      "fact_type": "FACT_CONDITION",
      "raw_name": "Hypertension",
      "assertion": "present",
      "status": "active",
      "data": {
        "condition_raw": "Hypertension",
        "status": "active",
        "control": "borderline"
      },
      "tags": [
        "FACT_CONDITION",
        "COND_HYPERTENSION",
        "ORGAN_CARDIAC",
        "ORGAN_VASCULAR",
        "ASSERT_PRESENT",
        "TEMP_CHRONIC"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_cond_003",
      "fact_type": "FACT_CONDITION",
      "raw_name": "Hyperlipidemia",
      "assertion": "present",
      "status": "active",
      "data": {
        "condition_raw": "Hyperlipidemia",
        "status": "active",
        "control": "at goal"
      },
      "tags": [
        "FACT_CONDITION",
        "COND_DYSLIPIDEMIA",
        "ORGAN_CARDIAC",
        "ORGAN_VASCULAR",
        "ASSERT_PRESENT",
        "TEMP_CHRONIC"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_proc_001",
      "fact_type": "FACT_PROCEDURE",
      "raw_name": "s/p appendectomy 1995",
      "assertion": "present",
      "data": {
        "procedure_raw": "appendectomy",
        "date": "1995",
        "indication": "presumed appendicitis"
      },
      "tags": [
        "FACT_PROCEDURE",
        "PROC_SURGERY_MINOR",
        "PROC_APPENDECTOMY",
        "ORGAN_GI",
        "ASSERT_HISTORY_OF",
        "TEMP_PAST"
      ],
      "confidence": 0.95
    },
    {
      "id": "acn_cond_004",
      "fact_type": "FACT_CONDITION",
      "raw_name": "Father with CAD, MI at age 58",
      "assertion": "present",
      "subject": "family",
      "status": "unknown",
      "data": {
        "condition_raw": "CAD, MI",
        "family_member": "father",
        "age_at_diagnosis": 58
      },
      "tags": [
        "FACT_CONDITION",
        "COND_CAD",
        "COND_MI",
        "ORGAN_CARDIAC",
        "ASSERT_FAMILY_HISTORY"
      ],
      "confidence": 0.98
    },
    {
      "id": "acn_cond_005",
      "fact_type": "FACT_CONDITION",
      "raw_name": "Mother with Type 2 diabetes",
      "assertion": "present",
      "subject": "family",
      "status": "unknown",
      "data": {
        "condition_raw": "Type 2 diabetes",
        "family_member": "mother"
      },
      "tags": [
        "FACT_CONDITION",
        "COND_DIABETES_TYPE2",
        "ORGAN_ENDOCRINE",
        "ASSERT_FAMILY_HISTORY"
      ],
      "confidence": 0.98
    },
    {
      "id": "acn_sym_001",
      "fact_type": "FACT_SYMPTOM",
      "raw_name": "Denies chest pain",
      "assertion": "absent",
      "data": {
        "symptom_raw": "chest pain",
        "present": false
      },
      "tags": [
        "FACT_SYMPTOM",
        "SYMPTOM_CHEST_PAIN",
        "ORGAN_CARDIAC",
        "ASSERT_NEGATED",
        "TEMP_CURRENT"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_sym_002",
      "fact_type": "FACT_SYMPTOM",
      "raw_name": "Denies shortness of breath",
      "assertion": "absent",
      "data": {
        "symptom_raw": "shortness of breath",
        "present": false
      },
      "tags": [
        "FACT_SYMPTOM",
        "SYMPTOM_SHORTNESS_OF_BREATH",
        "ORGAN_RESPIRATORY",
        "ORGAN_CARDIAC",
        "ASSERT_NEGATED",
        "TEMP_CURRENT"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_sym_003",
      "fact_type": "FACT_SYMPTOM",
      "raw_name": "Denies palpitations",
      "assertion": "absent",
      "data": {
        "symptom_raw": "palpitations",
        "present": false
      },
      "tags": [
        "FACT_SYMPTOM",
        "SYMPTOM_PALPITATIONS",
        "ORGAN_CARDIAC",
        "ASSERT_NEGATED",
        "TEMP_CURRENT"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_sym_004",
      "fact_type": "FACT_SYMPTOM",
      "raw_name": "occasional mild headaches, usually in the morning, resolving with acetaminophen",
      "assertion": "present",
      "data": {
        "symptom_raw": "headaches",
        "onset": "occasional",
        "timing": "morning",
        "severity_description": "mild",
        "relieving_factors": "acetaminophen"
      },
      "tags": [
        "FACT_SYMPTOM",
        "SYMPTOM_HEADACHE",
        "ORGAN_NEURO",
        "ASSERT_PRESENT",
        "TEMP_INTERMITTENT",
        "SEV_MILD"
      ],
      "confidence": 0.95
    },
    {
      "id": "acn_med_001",
      "fact_type": "FACT_MEDICATION",
      "raw_name": "Metformin 1000mg BID",
      "assertion": "present",
      "status": "active",
      "data": {
        "drug_name_raw": "Metformin",
        "drug_name_inn": "metformin",
        "dose_value": 1000,
        "dose_unit": "mg",
        "route": "PO",
        "frequency": "BID"
      },
      "tags": [
        "FACT_MEDICATION",
        "MEDCLASS_BIGUANIDE",
        "MEDCLASS_ANTIDIABETIC_ORAL",
        "ORGAN_ENDOCRINE",
        "ASSERT_PRESENT",
        "TEMP_CURRENT"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_med_002",
      "fact_type": "FACT_MEDICATION",
      "raw_name": "Lisinopril 20mg daily",
      "assertion": "present",
      "status": "active",
      "data": {
        "drug_name_raw": "Lisinopril",
        "drug_name_inn": "lisinopril",
        "dose_value": 20,
        "dose_unit": "mg",
        "route": "PO",
        "frequency": "QD"
      },
      "tags": [
        "FACT_MEDICATION",
        "MEDCLASS_ACE_INHIBITOR",
        "MEDCLASS_ANTIHYPERTENSIVE",
        "ORGAN_CARDIAC",
        "ORGAN_RENAL",
        "ASSERT_PRESENT",
        "TEMP_CURRENT"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_med_003",
      "fact_type": "FACT_MEDICATION",
      "raw_name": "Atorvastatin 40mg daily",
      "assertion": "present",
      "status": "active",
      "data": {
        "drug_name_raw": "Atorvastatin",
        "drug_name_inn": "atorvastatin",
        "dose_value": 40,
        "dose_unit": "mg",
        "route": "PO",
        "frequency": "QD"
      },
      "tags": [
        "FACT_MEDICATION",
        "MEDCLASS_STATIN",
        "ORGAN_CARDIAC",
        "ORGAN_VASCULAR",
        "ASSERT_PRESENT",
        "TEMP_CURRENT"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_med_004",
      "fact_type": "FACT_MEDICATION",
      "raw_name": "Aspirin 81mg daily",
      "assertion": "present",
      "status": "active",
      "data": {
        "drug_name_raw": "Aspirin",
        "drug_name_inn": "acetylsalicylic acid",
        "dose_value": 81,
        "dose_unit": "mg",
        "route": "PO",
        "frequency": "QD"
      },
      "tags": [
        "FACT_MEDICATION",
        "MEDCLASS_ANTIPLATELET",
        "ORGAN_CARDIAC",
        "ORGAN_VASCULAR",
        "ORGAN_HEME",
        "ASSERT_PRESENT",
        "TEMP_CURRENT"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_allergy_001",
      "fact_type": "FACT_ALLERGY",
      "raw_name": "Penicillin (rash)",
      "assertion": "present",
      "status": "active",
      "data": {
        "allergen": "Penicillin",
        "reaction": "rash",
        "severity": "moderate"
      },
      "tags": [
        "FACT_ALLERGY",
        "ORGAN_IMMUNE",
        "ORGAN_DERM",
        "MEDCLASS_PENICILLIN",
        "ASSERT_PRESENT",
        "TEMP_CHRONIC"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_vital_001",
      "fact_type": "FACT_VITAL",
      "raw_name": "BP: 138/84 mmHg",
      "assertion": "present",
      "data": {
        "vital_type": "blood_pressure",
        "systolic": 138,
        "diastolic": 84,
        "unit": "mmHg"
      },
      "tags": [
        "FACT_VITAL",
        "VITAL_BP",
        "ORGAN_CARDIAC",
        "ORGAN_VASCULAR",
        "TEMP_CURRENT"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_vital_002",
      "fact_type": "FACT_VITAL",
      "raw_name": "HR: 72 bpm",
      "assertion": "present",
      "data": {
        "vital_type": "heart_rate",
        "value": 72,
        "unit": "bpm"
      },
      "tags": [
        "FACT_VITAL",
        "VITAL_HEART_RATE",
        "ORGAN_CARDIAC",
        "TEMP_CURRENT"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_vital_003",
      "fact_type": "FACT_VITAL",
      "raw_name": "Weight: 198 lbs, BMI: 29.2",
      "assertion": "present",
      "data": {
        "vital_type": "weight",
        "value": 198,
        "unit": "lbs",
        "bmi": 29.2
      },
      "tags": [
        "FACT_VITAL",
        "VITAL_WEIGHT",
        "VITAL_BMI",
        "ORGAN_GENERAL",
        "TEMP_CURRENT"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_lab_001",
      "fact_type": "FACT_LAB",
      "raw_name": "HbA1c: 7.4%",
      "assertion": "present",
      "data": {
        "test_name": "HbA1c",
        "value": 7.4,
        "unit": "%",
        "reference_range": "<7.0",
        "interpretation": "high",
        "collection_date": "2025-12-28"
      },
      "tags": [
        "FACT_LAB",
        "LAB_GLUCOSE_A1C",
        "ORGAN_ENDOCRINE",
        "TEMP_RECENT"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_lab_002",
      "fact_type": "FACT_LAB",
      "raw_name": "Creatinine: 1.1 mg/dL",
      "assertion": "present",
      "data": {
        "test_name": "Creatinine",
        "value": 1.1,
        "unit": "mg/dL",
        "reference_range": "0.7-1.3",
        "interpretation": "normal",
        "collection_date": "2025-12-28"
      },
      "tags": [
        "FACT_LAB",
        "LAB_RENAL_FUNCTION",
        "ORGAN_RENAL",
        "TEMP_RECENT"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_lab_003",
      "fact_type": "FACT_LAB",
      "raw_name": "eGFR: 72 mL/min",
      "assertion": "present",
      "data": {
        "test_name": "eGFR",
        "value": 72,
        "unit": "mL/min",
        "interpretation": "mildly decreased",
        "collection_date": "2025-12-28"
      },
      "tags": [
        "FACT_LAB",
        "LAB_RENAL_FUNCTION",
        "ORGAN_RENAL",
        "TEMP_RECENT"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_lab_004",
      "fact_type": "FACT_LAB",
      "raw_name": "Fasting glucose: 142 mg/dL",
      "assertion": "present",
      "data": {
        "test_name": "Fasting glucose",
        "value": 142,
        "unit": "mg/dL",
        "interpretation": "high",
        "collection_date": "2025-12-28"
      },
      "tags": [
        "FACT_LAB",
        "LAB_GLUCOSE_A1C",
        "ORGAN_ENDOCRINE",
        "TEMP_RECENT"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_lab_005",
      "fact_type": "FACT_LAB",
      "raw_name": "LDL: 98 mg/dL",
      "assertion": "present",
      "data": {
        "test_name": "LDL",
        "value": 98,
        "unit": "mg/dL",
        "interpretation": "near optimal",
        "collection_date": "2025-12-28"
      },
      "tags": [
        "FACT_LAB",
        "LAB_LIPIDS",
        "ORGAN_CARDIAC",
        "ORGAN_VASCULAR",
        "TEMP_RECENT"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_lab_006",
      "fact_type": "FACT_LAB",
      "raw_name": "HDL: 42 mg/dL",
      "assertion": "present",
      "data": {
        "test_name": "HDL",
        "value": 42,
        "unit": "mg/dL",
        "interpretation": "low",
        "collection_date": "2025-12-28"
      },
      "tags": [
        "FACT_LAB",
        "LAB_LIPIDS",
        "ORGAN_CARDIAC",
        "ORGAN_VASCULAR",
        "TEMP_RECENT"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_instr_001",
      "fact_type": "FACT_INSTRUCTION",
      "raw_name": "Increase Metformin to 1000mg TID with meals",
      "assertion": "present",
      "data": {
        "instruction_type": "medication_change",
        "medication": "Metformin",
        "new_dose": "1000mg TID",
        "instructions": "with meals"
      },
      "tags": [
        "FACT_INSTRUCTION",
        "FACT_MEDICATION",
        "MEDCLASS_BIGUANIDE",
        "ORGAN_ENDOCRINE",
        "TEMP_CURRENT"
      ],
      "confidence": 0.98
    },
    {
      "id": "acn_instr_002",
      "fact_type": "FACT_INSTRUCTION",
      "raw_name": "Return in 3 months, repeat A1c",
      "assertion": "present",
      "data": {
        "instruction_type": "follow_up",
        "timeframe": "3 months",
        "tests_ordered": [
          "A1c"
        ]
      },
      "tags": [
        "FACT_INSTRUCTION",
        "EVENT_FOLLOWUP",
        "LAB_GLUCOSE_A1C",
        "ORGAN_ENDOCRINE"
      ],
      "confidence": 0.98
    }
  ],
  "text_chunks": [
    {
      "raw_text": "62-year-old male with history of Type 2 diabetes mellitus (diagnosed 2018) and hypertension presents for routine follow-up. Patient reports good compliance with medications. Denies chest pain, shortness of breath, or palpitations. Reports occasional mild headaches, usually in the morning, resolving with acetaminophen. Blood sugars have been running 120-150 fasting per home monitoring.",
      "tags": [
        "COND_DIABETES_TYPE2",
        "COND_HYPERTENSION",
        "SYMPTOM_HEADACHE",
        "ORGAN_ENDOCRINE",
        "ORGAN_CARDIAC"
      ],
      "chunk_type": "narrative"
    },
    {
      "raw_text": "Assessment: Type 2 diabetes suboptimally controlled with A1c 7.4%. Hypertension borderline controlled with BP 138/84. Hyperlipidemia at goal on current statin therapy. Plan includes increasing Metformin to 1000mg TID, continuing current antihypertensive and statin, with follow-up in 3 months.",
      "tags": [
        "COND_DIABETES_TYPE2",
        "COND_HYPERTENSION",
        "COND_DYSLIPIDEMIA",
        "FACT_INSTRUCTION"
      ],
      "chunk_type": "structured"
    }
  ],
  "extraction_notes": "Comprehensive office visit note with clear documentation. All sections extracted. Family history notable for cardiac disease and diabetes."
}
```

## Example 2.1: Primary Care Office Visit Note

**Raw Input:**
```
OFFICE VISIT NOTE
Date: 01/20/2025
Provider: Dr. Amanda Torres, MD

CHIEF COMPLAINT: Follow-up diabetes and hypertension

HISTORY OF PRESENT ILLNESS:
62-year-old male with PMH of T2DM (diagnosed 2019), HTN, and hyperlipidemia presents 
for routine follow-up. Patient reports good compliance with medications. He checks his 
blood sugar at home and states levels have been "mostly in the 120s fasting." Denies 
any hypoglycemic episodes. Denies chest pain, shortness of breath, or palpitations.
He does report occasional headaches, usually in the morning, which he attributes to 
stress at work. Denies vision changes. Reports mild bilateral lower extremity edema 
that is worse at the end of the day.

PAST MEDICAL HISTORY:
- Type 2 Diabetes Mellitus (2019)
- Hypertension (2015)
- Hyperlipidemia (2018)
- GERD (controlled)
- h/o appendectomy (1995)

FAMILY HISTORY:
- Father: MI at age 58, deceased
- Mother: T2DM, HTN, alive at 85
- Brother: CAD, s/p stent placement

SOCIAL HISTORY:
- Former smoker, quit 10 years ago (20 pack-year history)
- Occasional alcohol (1-2 drinks/week)
- Works as accountant, sedentary job

ALLERGIES:
- Penicillin (rash)
- Sulfa drugs (anaphylaxis)

CURRENT MEDICATIONS:
1. Metformin 1000mg BID
2. Glipizide 5mg daily
3. Lisinopril 20mg daily
4. Amlodipine 5mg daily
5. Atorvastatin 40mg at bedtime
6. Omeprazole 20mg daily
7. Aspirin 81mg daily

VITAL SIGNS:
- BP: 142/88 mmHg
- HR: 78 bpm, regular
- RR: 16/min
- Temp: 98.4°F
- SpO2: 98% on RA
- Weight: 198 lbs (was 195 lbs 3 months ago)
- Height: 5'10"
- BMI: 28.4

PHYSICAL EXAM:
General: Alert, oriented, NAD
HEENT: PERRLA, EOMI, no JVD
CV: RRR, no murmurs, S1/S2 normal
Lungs: CTA bilaterally, no wheezes/rales
Abd: Soft, NT/ND, +BS
Extremities: 1+ pitting edema bilaterally to ankles, pulses 2+ DP/PT bilaterally
Neuro: CN II-XII intact, sensation intact to monofilament bilateral feet

LABS (from 01/15/2025):
- HbA1c: 7.2% (was 7.5% 6 months ago)
- Fasting glucose: 128 mg/dL
- Creatinine: 1.1 mg/dL (eGFR 72)
- BUN: 18 mg/dL
- Na: 140 mEq/L
- K: 4.2 mEq/L
- LDL: 82 mg/dL
- HDL: 45 mg/dL
- Triglycerides: 165 mg/dL
- Total cholesterol: 160 mg/dL
- AST: 24 U/L
- ALT: 28 U/L

ASSESSMENT AND PLAN:
1. Type 2 Diabetes Mellitus - improved control
   - HbA1c improved from 7.5% to 7.2%
   - Continue current regimen
   - Reinforce diet and exercise
   - Recheck HbA1c in 3 months

2. Hypertension - suboptimally controlled
   - BP 142/88, goal <130/80
   - Increase Lisinopril to 40mg daily
   - Consider adding chlorthalidone if not at goal in 4 weeks
   - Low sodium diet counseling

3. Hyperlipidemia - at goal
   - LDL 82, HDL 45
   - Continue Atorvastatin 40mg
   - Encourage exercise to raise HDL

4. Lower extremity edema - new
   - Mild, likely related to amlodipine
   - Will monitor, consider switching to different CCB if worsens

5. CKD Stage 2 - stable
   - eGFR 72, Cr 1.1
   - Continue ACE inhibitor for renal protection
   - Annual microalbumin check ordered

6. Morning headaches
   - Likely tension-type related to stress and suboptimal BP
   - Encouraged stress management techniques
   - Should improve with better BP control
   - Return if worsens or new features

DISPOSITION:
Follow up in 4 weeks for BP check
HbA1c, CMP, lipid panel in 3 months
Referral to ophthalmology for diabetic eye exam (overdue)
```

**Expected Extraction (Abbreviated - showing key facts):**

```json
{
  "facts": [
    {
      "id": "acn_enc_001",
      "fact_type": "FACT_ENCOUNTER",
      "raw_name": "Office visit follow-up diabetes and hypertension",
      "assertion": "present",
      "data": {
        "encounter_type": "office_visit",
        "date": "2025-01-20",
        "provider": "Dr. Amanda Torres, MD",
        "chief_complaint": "Follow-up diabetes and hypertension"
      },
      "tags": [
        "FACT_ENCOUNTER",
        "EVENT_FOLLOWUP",
        "ORGAN_ENDOCRINE",
        "ORGAN_CARDIAC"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_cond_001",
      "fact_type": "FACT_CONDITION",
      "raw_name": "Type 2 Diabetes Mellitus (diagnosed 2019)",
      "assertion": "present",
      "status": "active",
      "data": {
        "condition_raw": "Type 2 Diabetes Mellitus",
        "onset_date": "2019",
        "status": "active",
        "control_status": "improved"
      },
      "tags": [
        "FACT_CONDITION",
        "COND_DIABETES",
        "COND_DIABETES_TYPE2",
        "ORGAN_ENDOCRINE",
        "ASSERT_PRESENT",
        "TEMP_CHRONIC"
      ],
      "confidence": 0.98
    },
    {
      "id": "acn_cond_002",
      "fact_type": "FACT_CONDITION",
      "raw_name": "Hypertension (2015)",
      "assertion": "present",
      "status": "active",
      "data": {
        "condition_raw": "Hypertension",
        "onset_date": "2015",
        "status": "active",
        "control_status": "suboptimal"
      },
      "tags": [
        "FACT_CONDITION",
        "COND_HYPERTENSION",
        "ORGAN_CARDIAC",
        "ORGAN_VASCULAR",
        "ASSERT_PRESENT",
        "TEMP_CHRONIC"
      ],
      "confidence": 0.98
    },
    {
      "id": "acn_cond_003",
      "fact_type": "FACT_CONDITION",
      "raw_name": "CKD Stage 2",
      "assertion": "present",
      "status": "active",
      "data": {
        "condition_raw": "CKD Stage 2",
        "status": "active",
        "staging": "Stage 2",
        "egfr": 72
      },
      "tags": [
        "FACT_CONDITION",
        "COND_CKD",
        "COND_CKD_STAGE2",
        "ORGAN_RENAL",
        "ASSERT_PRESENT",
        "TEMP_CHRONIC"
      ],
      "confidence": 0.95
    },
    {
      "id": "acn_sym_001",
      "fact_type": "FACT_SYMPTOM",
      "raw_name": "Denies chest pain",
      "assertion": "absent",
      "data": {
        "symptom_raw": "chest pain",
        "present": false
      },
      "tags": [
        "FACT_SYMPTOM",
        "SYMPTOM_CHEST_PAIN",
        "ORGAN_CARDIAC",
        "ASSERT_NEGATED",
        "TEMP_CURRENT"
      ],
      "confidence": 0.96
    },
    {
      "id": "acn_sym_002",
      "fact_type": "FACT_SYMPTOM",
      "raw_name": "Denies shortness of breath",
      "assertion": "absent",
      "data": {
        "symptom_raw": "shortness of breath",
        "present": false
      },
      "tags": [
        "FACT_SYMPTOM",
        "SYMPTOM_SHORTNESS_OF_BREATH",
        "ORGAN_RESPIRATORY",
        "ORGAN_CARDIAC",
        "ASSERT_NEGATED",
        "TEMP_CURRENT"
      ],
      "confidence": 0.96
    },
    {
      "id": "acn_sym_003",
      "fact_type": "FACT_SYMPTOM",
      "raw_name": "occasional headaches, usually in the morning",
      "assertion": "present",
      "data": {
        "symptom_raw": "headaches",
        "present": true,
        "frequency": "occasional",
        "timing": "morning",
        "attributed_to": "stress at work"
      },
      "tags": [
        "FACT_SYMPTOM",
        "SYMPTOM_HEADACHE",
        "ORGAN_NEURO",
        "ASSERT_PRESENT",
        "TEMP_CURRENT",
        "TEMP_INTERMITTENT",
        "SEV_MILD"
      ],
      "confidence": 0.93
    },
    {
      "id": "acn_sym_004",
      "fact_type": "FACT_SYMPTOM",
      "raw_name": "mild bilateral lower extremity edema worse at end of day",
      "assertion": "present",
      "data": {
        "symptom_raw": "lower extremity edema",
        "present": true,
        "severity": "mild",
        "laterality": "bilateral",
        "pattern": "worse at end of day",
        "possible_cause": "amlodipine"
      },
      "tags": [
        "FACT_SYMPTOM",
        "SYMPTOM_EDEMA",
        "ORGAN_VASCULAR",
        "ORGAN_MSK",
        "ASSERT_PRESENT",
        "TEMP_CURRENT",
        "SEV_MILD"
      ],
      "confidence": 0.94
    },
    {
      "id": "acn_fam_001",
      "fact_type": "FACT_FAMILY_HISTORY",
      "raw_name": "Father: MI at age 58, deceased",
      "assertion": "present",
      "subject": "family",
      "data": {
        "relative": "father",
        "condition": "myocardial infarction",
        "age_at_onset": 58,
        "outcome": "deceased"
      },
      "tags": [
        "FACT_FAMILY_HISTORY",
        "COND_MI",
        "ORGAN_CARDIAC",
        "ASSERT_FAMILY_HISTORY"
      ],
      "confidence": 0.97
    },
    {
      "id": "acn_fam_002",
      "fact_type": "FACT_FAMILY_HISTORY",
      "raw_name": "Mother: T2DM, HTN, alive at 85",
      "assertion": "present",
      "subject": "family",
      "data": {
        "relative": "mother",
        "conditions": [
          "Type 2 Diabetes",
          "Hypertension"
        ],
        "status": "alive",
        "current_age": 85
      },
      "tags": [
        "FACT_FAMILY_HISTORY",
        "COND_DIABETES",
        "COND_HYPERTENSION",
        "ORGAN_ENDOCRINE",
        "ORGAN_CARDIAC",
        "ASSERT_FAMILY_HISTORY"
      ],
      "confidence": 0.97
    },
    {
      "id": "acn_allergy_001",
      "fact_type": "FACT_ALLERGY",
      "raw_name": "Penicillin (rash)",
      "assertion": "present",
      "status": "active",
      "data": {
        "allergen": "Penicillin",
        "allergen_type": "medication",
        "reaction": "rash",
        "severity": "mild"
      },
      "tags": [
        "FACT_ALLERGY",
        "ORGAN_ALLERGY",
        "MEDCLASS_PENICILLIN",
        "ORGAN_DERM",
        "ORGAN_IMMUNE",
        "SEV_MILD"
      ],
      "confidence": 0.98
    },
    {
      "id": "acn_allergy_002",
      "fact_type": "FACT_ALLERGY",
      "raw_name": "Sulfa drugs (anaphylaxis)",
      "assertion": "present",
      "status": "active",
      "data": {
        "allergen": "Sulfa drugs",
        "allergen_type": "medication",
        "reaction": "anaphylaxis",
        "severity": "life-threatening"
      },
      "tags": [
        "FACT_ALLERGY",
        "ORGAN_ALLERGY",
        "MEDCLASS_SULFONAMIDE",
        "ORGAN_IMMUNE",
        "SEV_CRITICAL"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_soc_001",
      "fact_type": "FACT_SOCIAL_HISTORY",
      "raw_name": "Former smoker, quit 10 years ago (20 pack-year history)",
      "assertion": "present",
      "data": {
        "factor": "smoking",
        "status": "former",
        "quit_duration": "10 years",
        "pack_years": 20
      },
      "tags": [
        "FACT_SOCIAL_HISTORY",
        "SOCIAL_TOBACCO",
        "ORGAN_RESPIRATORY",
        "ORGAN_CARDIAC",
        "ASSERT_HISTORY_OF"
      ],
      "confidence": 0.97
    },
    {
      "id": "acn_med_001",
      "fact_type": "FACT_MEDICATION",
      "raw_name": "Metformin 1000mg BID",
      "assertion": "present",
      "status": "active",
      "data": {
        "drug_name_raw": "Metformin",
        "drug_name_inn": "metformin",
        "dose_value": 1000,
        "dose_unit": "mg",
        "route": "PO",
        "frequency": "BID"
      },
      "tags": [
        "FACT_MEDICATION",
        "MEDCLASS_ANTIDIABETIC_ORAL",
        "MEDCLASS_BIGUANIDE",
        "ORGAN_ENDOCRINE",
        "ASSERT_PRESENT",
        "TEMP_CURRENT"
      ],
      "confidence": 0.98
    },
    {
      "id": "acn_med_002",
      "fact_type": "FACT_MEDICATION",
      "raw_name": "Lisinopril 20mg daily - increase to 40mg",
      "assertion": "present",
      "status": "active",
      "data": {
        "drug_name_raw": "Lisinopril",
        "drug_name_inn": "lisinopril",
        "dose_value": 20,
        "dose_unit": "mg",
        "route": "PO",
        "frequency": "QD",
        "dose_change": "increase to 40mg"
      },
      "tags": [
        "FACT_MEDICATION",
        "MEDCLASS_ANTIHYPERTENSIVE",
        "MEDCLASS_ACE_INHIBITOR",
        "ORGAN_CARDIAC",
        "ORGAN_RENAL",
        "ASSERT_PRESENT",
        "TEMP_CURRENT"
      ],
      "confidence": 0.98
    },
    {
      "id": "acn_vital_001",
      "fact_type": "FACT_VITAL",
      "raw_name": "BP: 142/88 mmHg",
      "assertion": "present",
      "data": {
        "vital_type": "blood_pressure",
        "systolic": 142,
        "diastolic": 88,
        "unit": "mmHg",
        "interpretation": "elevated"
      },
      "tags": [
        "FACT_VITAL",
        "VITAL_BP",
        "ORGAN_CARDIAC",
        "ORGAN_VASCULAR",
        "TEMP_CURRENT"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_vital_002",
      "fact_type": "FACT_VITAL",
      "raw_name": "Weight: 198 lbs (was 195 lbs 3 months ago)",
      "assertion": "present",
      "data": {
        "vital_type": "weight",
        "value": 198,
        "unit": "lbs",
        "previous_value": 195,
        "previous_date": "3 months ago",
        "trend": "increased"
      },
      "tags": [
        "FACT_VITAL",
        "VITAL_WEIGHT",
        "ORGAN_GENERAL",
        "TEMP_CURRENT"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_lab_001",
      "fact_type": "FACT_LAB",
      "raw_name": "HbA1c: 7.2%",
      "assertion": "present",
      "data": {
        "test_name": "HbA1c",
        "value": 7.2,
        "unit": "%",
        "reference_range": "<7.0%",
        "interpretation": "slightly elevated",
        "previous_value": 7.5,
        "trend": "improved"
      },
      "tags": [
        "FACT_LAB",
        "LAB_GLUCOSE_A1C",
        "ORGAN_ENDOCRINE",
        "TEMP_CURRENT"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_lab_002",
      "fact_type": "FACT_LAB",
      "raw_name": "Creatinine: 1.1 mg/dL (eGFR 72)",
      "assertion": "present",
      "data": {
        "test_name": "Creatinine",
        "value": 1.1,
        "unit": "mg/dL",
        "reference_range": "0.7-1.3 mg/dL",
        "interpretation": "normal",
        "egfr": 72,
        "egfr_interpretation": "mildly decreased (CKD Stage 2)"
      },
      "tags": [
        "FACT_LAB",
        "LAB_RENAL_FUNCTION",
        "ORGAN_RENAL",
        "TEMP_CURRENT"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_lab_003",
      "fact_type": "FACT_LAB",
      "raw_name": "LDL: 82 mg/dL",
      "assertion": "present",
      "data": {
        "test_name": "LDL Cholesterol",
        "value": 82,
        "unit": "mg/dL",
        "reference_range": "<100 mg/dL",
        "interpretation": "at goal"
      },
      "tags": [
        "FACT_LAB",
        "LAB_LIPIDS",
        "ORGAN_CARDIAC",
        "TEMP_CURRENT"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_proc_001",
      "fact_type": "FACT_PROCEDURE",
      "raw_name": "h/o appendectomy (1995)",
      "assertion": "present",
      "data": {
        "procedure_raw": "appendectomy",
        "date": "1995",
        "type": "surgical"
      },
      "tags": [
        "FACT_PROCEDURE",
        "PROC_SURGERY_MINOR",
        "ORGAN_GI",
        "ASSERT_HISTORY_OF",
        "TEMP_PAST"
      ],
      "confidence": 0.95
    },
    {
      "id": "acn_instr_001",
      "fact_type": "FACT_INSTRUCTION",
      "raw_name": "Follow up in 4 weeks for BP check",
      "assertion": "present",
      "data": {
        "instruction_type": "follow_up",
        "timeframe": "4 weeks",
        "purpose": "BP check"
      },
      "tags": [
        "FACT_INSTRUCTION",
        "EVENT_FOLLOWUP",
        "ORGAN_CARDIAC"
      ],
      "confidence": 0.97
    },
    {
      "id": "acn_instr_002",
      "fact_type": "FACT_INSTRUCTION",
      "raw_name": "Referral to ophthalmology for diabetic eye exam",
      "assertion": "present",
      "data": {
        "instruction_type": "referral",
        "specialty": "ophthalmology",
        "purpose": "diabetic eye exam",
        "urgency": "overdue"
      },
      "tags": [
        "FACT_INSTRUCTION",
        "ORGAN_OPHTHALMIC",
        "COND_DIABETES"
      ],
      "confidence": 0.97
    }
  ]
}
```

---

## Example 2.2: Emergency Department Note

**Raw Input:**
```
EMERGENCY DEPARTMENT NOTE
Date/Time: 01/22/2025 03:45

Patient: James Anderson  Age: 55  MRN: 12345678

CHIEF COMPLAINT: Chest pain

TRIAGE: ESI Level 2

HISTORY OF PRESENT ILLNESS:
55 y/o male with history of HTN, HLD, and 40 pack-year smoking history presents with 
sudden onset substernal chest pain that started 2 hours ago while watching TV. Patient 
describes pain as pressure-like, 8/10 in severity, radiating to left arm and jaw. 
Associated with diaphoresis and nausea. No relief with rest. Patient took 2 aspirin 
at home prior to arrival. 

Denies recent illness, trauma, palpitations, or syncope. No prior episodes of similar 
chest pain. No known cardiac history.

PAST MEDICAL HISTORY:
- Hypertension
- Hyperlipidemia
- Obesity

MEDICATIONS:
- Lisinopril 10mg daily (not compliant)
- Atorvastatin 20mg daily (not compliant)

ALLERGIES: NKDA

SOCIAL HISTORY:
- Active smoker, 40 pack-years
- Social alcohol
- No illicit drug use

VITAL SIGNS ON ARRIVAL:
- BP: 168/102 mmHg
- HR: 98 bpm
- RR: 22/min
- SpO2: 95% on RA
- Temp: 98.6°F

PHYSICAL EXAM:
General: Anxious male in moderate distress, diaphoretic
CV: Tachycardic, regular, no murmurs, no S3/S4
Lungs: Clear bilaterally
Abd: Soft, non-tender
Ext: No edema, pulses 2+ bilateral

INITIAL WORKUP:
ECG (03:50): ST elevation in leads V1-V4, II, III, aVF - STEMI
Troponin I: 2.8 ng/mL (elevated, normal <0.04)

ASSESSMENT: 
STEMI - Anterior/Inferior MI

INTERVENTIONS:
- Aspirin 325mg given (additional to home dose)
- Heparin bolus 60 units/kg, then 12 units/kg/hr
- Nitroglycerin SL x3, then drip started
- Morphine 4mg IV for pain
- Cardiology consulted - patient taken emergently to cath lab

DISPOSITION: Cath lab for emergent PCI
Code STEMI activated at 03:55
Door-to-balloon time goal <90 minutes
```

**Expected Extraction:**
```json
{
  "facts": [
    {
      "id": "acn_enc_001",
      "fact_type": "FACT_ENCOUNTER",
      "raw_name": "ED visit for chest pain - STEMI",
      "assertion": "present",
      "data": {
        "encounter_type": "emergency",
        "date": "2025-01-22",
        "time": "03:45",
        "triage_level": "ESI 2",
        "chief_complaint": "Chest pain",
        "disposition": "cath lab"
      },
      "tags": [
        "FACT_ENCOUNTER",
        "EVENT_ER_VISIT",
        "ORGAN_CARDIAC",
        "SEV_CRITICAL"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_cond_001",
      "fact_type": "FACT_CONDITION",
      "raw_name": "STEMI - Anterior/Inferior MI",
      "assertion": "present",
      "status": "active",
      "data": {
        "condition_raw": "STEMI - Anterior/Inferior MI",
        "condition_normalized": "ST-Elevation Myocardial Infarction",
        "location": [
          "anterior",
          "inferior"
        ],
        "status": "active",
        "onset": "2025-01-22 ~01:45"
      },
      "tags": [
        "FACT_CONDITION",
        "COND_MI",
        "COND_MI_STEMI",
        "ORGAN_CARDIAC",
        "ASSERT_PRESENT",
        "TEMP_ACUTE",
        "SEV_CRITICAL"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_sym_001",
      "fact_type": "FACT_SYMPTOM",
      "raw_name": "substernal chest pain, pressure-like, 8/10, radiating to left arm and jaw",
      "assertion": "present",
      "data": {
        "symptom_raw": "substernal chest pain",
        "present": true,
        "quality": "pressure-like",
        "severity_scale": "8/10",
        "radiation": [
          "left arm",
          "jaw"
        ],
        "onset": "sudden",
        "duration": "2 hours",
        "trigger": "at rest (watching TV)",
        "relieving_factors": "none"
      },
      "tags": [
        "FACT_SYMPTOM",
        "SYMPTOM_CHEST_PAIN",
        "ORGAN_CARDIAC",
        "ASSERT_PRESENT",
        "TEMP_ACUTE",
        "TEMP_ONSET_SUDDEN",
        "SEV_SEVERE"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_sym_002",
      "fact_type": "FACT_SYMPTOM",
      "raw_name": "diaphoresis and nausea",
      "assertion": "present",
      "data": {
        "symptoms": [
          {
            "symptom_raw": "diaphoresis",
            "present": true
          },
          {
            "symptom_raw": "nausea",
            "present": true
          }
        ]
      },
      "tags": [
        "FACT_SYMPTOM",
        "SYMPTOM_DIAPHORESIS",
        "SYMPTOM_NAUSEA_VOMITING",
        "ORGAN_CARDIAC",
        "ORGAN_GI",
        "ASSERT_PRESENT",
        "TEMP_ACUTE"
      ],
      "confidence": 0.98
    },
    {
      "id": "acn_lab_001",
      "fact_type": "FACT_LAB",
      "raw_name": "Troponin I: 2.8 ng/mL (elevated)",
      "assertion": "present",
      "data": {
        "test_name": "Troponin I",
        "value": 2.8,
        "unit": "ng/mL",
        "reference_range": "<0.04 ng/mL",
        "interpretation": "critical high",
        "critical_value": true
      },
      "tags": [
        "FACT_LAB",
        "LAB_CARDIAC_MARKERS",
        "ORGAN_CARDIAC",
        "TEMP_CURRENT",
        "SEV_CRITICAL"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_proc_001",
      "fact_type": "FACT_PROCEDURE",
      "raw_name": "ECG showing ST elevation V1-V4, II, III, aVF",
      "assertion": "present",
      "data": {
        "procedure_raw": "ECG",
        "date": "2025-01-22",
        "time": "03:50",
        "findings": "ST elevation in leads V1-V4, II, III, aVF",
        "interpretation": "STEMI"
      },
      "tags": [
        "FACT_PROCEDURE",
        "PROC_ECG",
        "ORGAN_CARDIAC",
        "TEMP_CURRENT"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_proc_002",
      "fact_type": "FACT_PROCEDURE",
      "raw_name": "Emergent PCI - cath lab",
      "assertion": "present",
      "data": {
        "procedure_raw": "Percutaneous Coronary Intervention",
        "status": "planned/emergent",
        "indication": "STEMI"
      },
      "tags": [
        "FACT_PROCEDURE",
        "PROC_PCI",
        "ORGAN_CARDIAC",
        "TEMP_CURRENT",
        "SEV_CRITICAL"
      ],
      "confidence": 0.98
    },
    {
      "id": "acn_med_001",
      "fact_type": "FACT_MEDICATION",
      "raw_name": "Aspirin 325mg given",
      "assertion": "present",
      "status": "active",
      "data": {
        "drug_name_raw": "Aspirin",
        "drug_name_inn": "acetylsalicylic acid",
        "dose_value": 325,
        "dose_unit": "mg",
        "route": "PO",
        "frequency": "ONCE",
        "context": "acute STEMI treatment"
      },
      "tags": [
        "FACT_MEDICATION",
        "MEDCLASS_ANTIPLATELET",
        "ORGAN_CARDIAC",
        "ORGAN_HEME",
        "ASSERT_PRESENT",
        "TEMP_CURRENT"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_med_002",
      "fact_type": "FACT_MEDICATION",
      "raw_name": "Heparin bolus 60 units/kg, then 12 units/kg/hr",
      "assertion": "present",
      "status": "active",
      "data": {
        "drug_name_raw": "Heparin",
        "drug_name_inn": "heparin",
        "loading_dose": "60 units/kg",
        "maintenance_dose": "12 units/kg/hr",
        "route": "IV",
        "context": "acute STEMI anticoagulation"
      },
      "tags": [
        "FACT_MEDICATION",
        "MEDCLASS_ANTICOAGULANT",
        "MEDCLASS_ANTICOAGULANT_HEPARIN",
        "ORGAN_CARDIAC",
        "ORGAN_HEME",
        "ASSERT_PRESENT",
        "TEMP_CURRENT"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_med_003",
      "fact_type": "FACT_MEDICATION",
      "raw_name": "Nitroglycerin SL x3, then drip",
      "assertion": "present",
      "status": "active",
      "data": {
        "drug_name_raw": "Nitroglycerin",
        "drug_name_inn": "glyceryl trinitrate",
        "initial": "sublingual x3",
        "followed_by": "IV drip",
        "indication": "chest pain, STEMI"
      },
      "tags": [
        "FACT_MEDICATION",
        "MEDCLASS_NITRATE",
        "ORGAN_CARDIAC",
        "ASSERT_PRESENT",
        "TEMP_CURRENT"
      ],
      "confidence": 0.98,
      "links": [
        {
          "target": "acn_cond_001",
          "relationship": "indicated_for",
          "rationale": "indication stated: chest pain, STEMI"
        }
      ]
    },
    {
      "id": "acn_vital_001",
      "fact_type": "FACT_VITAL",
      "raw_name": "BP: 168/102 mmHg",
      "assertion": "present",
      "data": {
        "vital_type": "blood_pressure",
        "systolic": 168,
        "diastolic": 102,
        "unit": "mmHg",
        "interpretation": "hypertensive"
      },
      "tags": [
        "FACT_VITAL",
        "VITAL_BP",
        "ORGAN_CARDIAC",
        "TEMP_CURRENT"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_vital_002",
      "fact_type": "FACT_VITAL",
      "raw_name": "HR: 98 bpm",
      "assertion": "present",
      "data": {
        "vital_type": "heart_rate",
        "value": 98,
        "unit": "bpm",
        "rhythm": "regular",
        "interpretation": "tachycardic"
      },
      "tags": [
        "FACT_VITAL",
        "VITAL_HEART_RATE",
        "ORGAN_CARDIAC",
        "TEMP_CURRENT"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_vital_003",
      "fact_type": "FACT_VITAL",
      "raw_name": "SpO2: 95% on RA",
      "assertion": "present",
      "data": {
        "vital_type": "oxygen_saturation",
        "value": 95,
        "unit": "%",
        "supplemental_o2": false,
        "interpretation": "borderline low"
      },
      "tags": [
        "FACT_VITAL",
        "VITAL_O2_SAT",
        "ORGAN_RESPIRATORY",
        "TEMP_CURRENT"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_soc_001",
      "fact_type": "FACT_SOCIAL_HISTORY",
      "raw_name": "Active smoker, 40 pack-years",
      "assertion": "present",
      "data": {
        "factor": "smoking",
        "status": "active",
        "pack_years": 40
      },
      "tags": [
        "FACT_SOCIAL_HISTORY",
        "SOCIAL_TOBACCO",
        "ORGAN_RESPIRATORY",
        "ORGAN_CARDIAC",
        "ASSERT_PRESENT",
        "TEMP_CURRENT"
      ],
      "confidence": 0.98
    }
  ]
}
```

## Example 3.ACN: Linked atomic notes (renal function and drug caution)

**Input (clinician dictation):**
```
Patient is a 64-year-old female with long-standing Type 2 Diabetes who comes in today complaining of burning during urination. I suspect a UTI, so I'm starting her on Amoxicillin. I checked her labs from this morning—her creatinine has jumped up to 2.1 and her eGFR dropped to 35. This is a noticeable drop from her renal baseline last year, likely chronic kidney disease progression. Because of her worsening kidneys, I'm worried about her clearance, so we need to watch her Metformin 500mg BID closely.
```

**Output:**
```json
{
  "source_type": "clinical_note",
  "facts": [
    {
      "id": "acn_obs_001",
      "fact_type": "FACT_OBSERVATION",
      "raw_name": "64-year-old female",
      "assertion": "present",
      "data": {
        "age": 64,
        "sex": "female"
      },
      "tags": [
        "FACT_OBSERVATION",
        "DEMO_AGE",
        "DEMO_SEX",
        "ASSERT_PRESENT"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_cond_001",
      "fact_type": "FACT_CONDITION",
      "raw_name": "long-standing Type 2 Diabetes",
      "assertion": "present",
      "status": "active",
      "data": {
        "condition_raw": "Type 2 diabetes",
        "status": "active"
      },
      "tags": [
        "FACT_CONDITION",
        "COND_DIABETES",
        "COND_DIABETES_TYPE2",
        "ORGAN_ENDOCRINE",
        "ASSERT_PRESENT",
        "TEMP_CHRONIC"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_sym_001",
      "fact_type": "FACT_SYMPTOM",
      "raw_name": "burning during urination",
      "assertion": "present",
      "data": {
        "symptom_raw": "dysuria",
        "present": true,
        "quality": "burning"
      },
      "tags": [
        "FACT_SYMPTOM",
        "SYMPTOM_DYSURIA",
        "ORGAN_GU",
        "ASSERT_PRESENT",
        "TEMP_ACUTE"
      ],
      "confidence": 0.97
    },
    {
      "id": "acn_cond_002",
      "fact_type": "FACT_CONDITION",
      "raw_name": "I suspect a UTI",
      "assertion": "possible",
      "status": "active",
      "data": {
        "condition_raw": "urinary tract infection",
        "status": "active"
      },
      "tags": [
        "FACT_CONDITION",
        "COND_UTI",
        "ORGAN_GU",
        "ORGAN_INFECTIOUS",
        "ASSERT_SUSPECTED",
        "TEMP_ACUTE"
      ],
      "confidence": 0.85,
      "links": [
        {
          "target": "acn_sym_001",
          "relationship": "manifested_by",
          "rationale": "dysuria prompted the suspicion"
        }
      ]
    },
    {
      "id": "acn_med_001",
      "fact_type": "FACT_MEDICATION",
      "raw_name": "starting her on Amoxicillin",
      "assertion": "present",
      "status": "active",
      "data": {
        "drug_name_raw": "Amoxicillin",
        "drug_name_inn": "amoxicillin",
        "dose_value": null,
        "frequency": null,
        "indication": "suspected UTI",
        "status": "started"
      },
      "tags": [
        "FACT_MEDICATION",
        "MEDCLASS_ANTIBIOTIC",
        "MEDCLASS_BETA_LACTAM",
        "MEDCLASS_PENICILLIN",
        "MEDCLASS_AMINOPENICILLIN",
        "ORGAN_INFECTIOUS",
        "ORGAN_GU",
        "ORGAN_RENAL",
        "ASSERT_PRESENT",
        "TEMP_CURRENT"
      ],
      "confidence": 0.95,
      "links": [
        {
          "target": "acn_cond_002",
          "relationship": "indicated_for",
          "rationale": "started for suspected UTI"
        }
      ]
    },
    {
      "id": "acn_lab_001",
      "fact_type": "FACT_LAB",
      "raw_name": "creatinine has jumped up to 2.1",
      "assertion": "present",
      "data": {
        "test_name": "Creatinine",
        "value": 2.1,
        "interpretation": "high"
      },
      "tags": [
        "FACT_LAB",
        "LAB_RENAL_FUNCTION",
        "ORGAN_RENAL",
        "ASSERT_WORSENING",
        "TEMP_RECENT"
      ],
      "confidence": 0.97
    },
    {
      "id": "acn_lab_002",
      "fact_type": "FACT_LAB",
      "raw_name": "eGFR dropped to 35",
      "assertion": "present",
      "data": {
        "test_name": "eGFR",
        "value": 35,
        "interpretation": "low"
      },
      "tags": [
        "FACT_LAB",
        "LAB_RENAL_FUNCTION",
        "ORGAN_RENAL",
        "ASSERT_WORSENING",
        "TEMP_RECENT"
      ],
      "confidence": 0.97
    },
    {
      "id": "acn_cond_003",
      "fact_type": "FACT_CONDITION",
      "raw_name": "likely chronic kidney disease progression",
      "assertion": "present",
      "status": "active",
      "data": {
        "condition_raw": "chronic kidney disease",
        "status": "worsening"
      },
      "tags": [
        "FACT_CONDITION",
        "COND_CKD",
        "ORGAN_RENAL",
        "ASSERT_SUSPECTED",
        "ASSERT_WORSENING",
        "TEMP_PROGRESSIVE"
      ],
      "confidence": 0.85,
      "links": [
        {
          "target": "acn_lab_001",
          "relationship": "manifested_by",
          "rationale": "creatinine up from last year's baseline"
        },
        {
          "target": "acn_lab_002",
          "relationship": "manifested_by",
          "rationale": "eGFR down from last year's baseline"
        }
      ]
    },
    {
      "id": "acn_med_002",
      "fact_type": "FACT_MEDICATION",
      "raw_name": "Metformin 500mg BID",
      "assertion": "present",
      "status": "active",
      "data": {
        "drug_name_raw": "Metformin",
        "drug_name_inn": "metformin",
        "dose_value": 500,
        "dose_unit": "mg",
        "frequency": "BID",
        "indication": "type 2 diabetes"
      },
      "tags": [
        "FACT_MEDICATION",
        "MEDCLASS_BIGUANIDE",
        "MEDCLASS_ANTIDIABETIC_ORAL",
        "ORGAN_ENDOCRINE",
        "ORGAN_RENAL",
        "ASSERT_PRESENT",
        "TEMP_CURRENT"
      ],
      "confidence": 0.98,
      "links": [
        {
          "target": "acn_cond_001",
          "relationship": "indicated_for",
          "rationale": "diabetes therapy"
        },
        {
          "target": "acn_lab_002",
          "relationship": "caution_due_to",
          "rationale": "worsening renal clearance; watch closely"
        },
        {
          "target": "acn_cond_003",
          "relationship": "caution_due_to",
          "rationale": "CKD progression"
        }
      ]
    }
  ],
  "extraction_notes": "UTI and CKD progression are clinician suspicions (ASSERT_SUSPECTED). Only Metformin is linked to the kidney findings, because the clinician connects them; Amoxicillin is not. The renal decline is expressed through the two lab facts tagged ASSERT_WORSENING rather than a separate event."
}
```
