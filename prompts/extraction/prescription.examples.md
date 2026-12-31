# Examples: prescription images

## Example 2.A

**Input (OCR text from prescription):**
```
Dr. Sarah Johnson, MD
123 Medical Center Dr

Patient: John Smith DOB: 05/15/1965
Date: 01/02/2026

Rx:
1. Metformin 500mg
   Take one tablet by mouth twice daily with meals
   #60 (sixty)
   Refills: 3

2. Lisinopril 10mg
   Take one tablet by mouth daily
   #30 (thirty)
   Refills: 5

3. Atorvastatin 20mg
   Take one tablet by mouth at bedtime
   #30 (thirty)
   Refills: 5

Signed: Dr. Sarah Johnson
```

**Output:**
```json
{
  "extraction_id": "rx-2026-01-02-001",
  "source_type": "prescription_image",
  "extraction_timestamp": "2026-01-02T10:30:00Z",
  "facts": [
    {
      "id": "acn_med_001",
      "fact_type": "FACT_MEDICATION",
      "raw_name": "Metformin 500mg Take one tablet by mouth twice daily with meals",
      "assertion": "present",
      "status": "active",
      "data": {
        "drug_name_raw": "Metformin",
        "drug_name_inn": "metformin",
        "dose_value": 500,
        "dose_unit": "mg",
        "route": "PO",
        "frequency": "BID",
        "quantity": 60,
        "refills": 3,
        "instructions": "take with meals",
        "start_date": "2026-01-02"
      },
      "tags": [
        "FACT_MEDICATION",
        "MEDCLASS_BIGUANIDE",
        "MEDCLASS_ANTIDIABETIC_ORAL",
        "ORGAN_ENDOCRINE",
        "ASSERT_PRESENT",
        "TEMP_CURRENT"
      ],
      "confidence": 0.98
    },
    {
      "id": "acn_med_002",
      "fact_type": "FACT_MEDICATION",
      "raw_name": "Lisinopril 10mg Take one tablet by mouth daily",
      "assertion": "present",
      "status": "active",
      "data": {
        "drug_name_raw": "Lisinopril",
        "drug_name_inn": "lisinopril",
        "dose_value": 10,
        "dose_unit": "mg",
        "route": "PO",
        "frequency": "QD",
        "quantity": 30,
        "refills": 5,
        "start_date": "2026-01-02"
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
      "confidence": 0.98
    },
    {
      "id": "acn_med_003",
      "fact_type": "FACT_MEDICATION",
      "raw_name": "Atorvastatin 20mg Take one tablet by mouth at bedtime",
      "assertion": "present",
      "status": "active",
      "data": {
        "drug_name_raw": "Atorvastatin",
        "drug_name_inn": "atorvastatin",
        "dose_value": 20,
        "dose_unit": "mg",
        "route": "PO",
        "frequency": "QHS",
        "quantity": 30,
        "refills": 5,
        "start_date": "2026-01-02"
      },
      "tags": [
        "FACT_MEDICATION",
        "MEDCLASS_STATIN",
        "ORGAN_CARDIAC",
        "ORGAN_VASCULAR",
        "ASSERT_PRESENT",
        "TEMP_CURRENT"
      ],
      "confidence": 0.98
    }
  ],
  "text_chunks": [
    {
      "raw_text": "Prescription from Dr. Sarah Johnson dated 2026-01-02 for patient John Smith. Three medications prescribed: Metformin 500mg BID for diabetes, Lisinopril 10mg daily for blood pressure, Atorvastatin 20mg at bedtime for cholesterol.",
      "tags": [
        "FACT_MEDICATION",
        "ORGAN_ENDOCRINE",
        "ORGAN_CARDIAC"
      ],
      "chunk_type": "structured"
    }
  ],
  "extraction_notes": "Clean prescription with clear handwriting/printing. All fields extracted with high confidence."
}
```

## Example 1.1: Multi-Medication Prescription (Clear Handwriting)

**Raw Input (OCR Result):**
```
Dr. Sarah Chen, MD
Internal Medicine
Date: 01/15/2025

Patient: John Smith DOB: 05/12/1965

Rx:
1. Metformin 500mg
   Take 1 tablet by mouth twice daily with meals
   #60 tablets, Refills: 3

2. Lisinopril 10mg
   Take 1 tablet by mouth once daily
   #30 tablets, Refills: 5

3. Atorvastatin 20mg
   Take 1 tablet by mouth at bedtime
   #30 tablets, Refills: 5

Dx: Type 2 DM, HTN, Hyperlipidemia
```

**Expected Extraction:**
```json
{
  "facts": [
    {
      "id": "acn_med_001",
      "fact_type": "FACT_MEDICATION",
      "raw_name": "Metformin 500mg Take 1 tablet by mouth twice daily with meals",
      "assertion": "present",
      "status": "active",
      "data": {
        "drug_name_raw": "Metformin",
        "drug_name_inn": "metformin",
        "drug_name_normalized": "metformin",
        "dose_value": 500,
        "dose_unit": "mg",
        "route": "PO",
        "frequency": "BID",
        "frequency_raw": "twice daily",
        "instructions": "with meals",
        "quantity": 60,
        "refills": 3
      },
      "tags": [
        "FACT_MEDICATION",
        "MEDCLASS_ANTIDIABETIC_ORAL",
        "MEDCLASS_BIGUANIDE",
        "ORGAN_ENDOCRINE",
        "ORGAN_GI",
        "ASSERT_PRESENT",
        "TEMP_CURRENT"
      ],
      "confidence": 0.97,
      "links": [
        {
          "target": "acn_cond_001",
          "relationship": "indicated_for",
          "rationale": "listed diagnosis Type 2 DM"
        }
      ]
    },
    {
      "id": "acn_med_002",
      "fact_type": "FACT_MEDICATION",
      "raw_name": "Lisinopril 10mg Take 1 tablet by mouth once daily",
      "assertion": "present",
      "status": "active",
      "data": {
        "drug_name_raw": "Lisinopril",
        "drug_name_inn": "lisinopril",
        "drug_name_normalized": "lisinopril",
        "dose_value": 10,
        "dose_unit": "mg",
        "route": "PO",
        "frequency": "QD",
        "frequency_raw": "once daily",
        "quantity": 30,
        "refills": 5
      },
      "tags": [
        "FACT_MEDICATION",
        "MEDCLASS_ANTIHYPERTENSIVE",
        "MEDCLASS_ACE_INHIBITOR",
        "ORGAN_CARDIAC",
        "ORGAN_VASCULAR",
        "ORGAN_RENAL",
        "ASSERT_PRESENT",
        "TEMP_CURRENT"
      ],
      "confidence": 0.98,
      "links": [
        {
          "target": "acn_cond_002",
          "relationship": "indicated_for",
          "rationale": "listed diagnosis HTN"
        }
      ]
    },
    {
      "id": "acn_med_003",
      "fact_type": "FACT_MEDICATION",
      "raw_name": "Atorvastatin 20mg Take 1 tablet by mouth at bedtime",
      "assertion": "present",
      "status": "active",
      "data": {
        "drug_name_raw": "Atorvastatin",
        "drug_name_inn": "atorvastatin",
        "drug_name_normalized": "atorvastatin",
        "dose_value": 20,
        "dose_unit": "mg",
        "route": "PO",
        "frequency": "QHS",
        "frequency_raw": "at bedtime",
        "quantity": 30,
        "refills": 5
      },
      "tags": [
        "FACT_MEDICATION",
        "MEDCLASS_STATIN",
        "ORGAN_CARDIAC",
        "ORGAN_HEPATIC",
        "ASSERT_PRESENT",
        "TEMP_CURRENT"
      ],
      "confidence": 0.98,
      "links": [
        {
          "target": "acn_cond_003",
          "relationship": "indicated_for",
          "rationale": "listed diagnosis hyperlipidemia"
        }
      ]
    },
    {
      "id": "acn_cond_001",
      "fact_type": "FACT_CONDITION",
      "raw_name": "Type 2 DM",
      "assertion": "present",
      "status": "active",
      "data": {
        "condition_raw": "Type 2 DM",
        "condition_normalized": "Type 2 Diabetes Mellitus",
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
      "confidence": 0.95
    },
    {
      "id": "acn_cond_002",
      "fact_type": "FACT_CONDITION",
      "raw_name": "HTN",
      "assertion": "present",
      "status": "active",
      "data": {
        "condition_raw": "HTN",
        "condition_normalized": "Hypertension",
        "status": "active"
      },
      "tags": [
        "FACT_CONDITION",
        "COND_HYPERTENSION",
        "ORGAN_CARDIAC",
        "ORGAN_VASCULAR",
        "ASSERT_PRESENT",
        "TEMP_CHRONIC"
      ],
      "confidence": 0.96
    },
    {
      "id": "acn_cond_003",
      "fact_type": "FACT_CONDITION",
      "raw_name": "Hyperlipidemia",
      "assertion": "present",
      "status": "active",
      "data": {
        "condition_raw": "Hyperlipidemia",
        "condition_normalized": "Hyperlipidemia",
        "status": "active"
      },
      "tags": [
        "FACT_CONDITION",
        "COND_DYSLIPIDEMIA",
        "ORGAN_CARDIAC",
        "ORGAN_VASCULAR",
        "ASSERT_PRESENT",
        "TEMP_CHRONIC"
      ],
      "confidence": 0.96
    }
  ],
  "text_chunks": [
    {
      "raw_text": "Prescription from Dr. Sarah Chen dated 01/15/2025. Patient John Smith prescribed Metformin 500mg twice daily with meals for Type 2 DM, Lisinopril 10mg once daily for HTN, and Atorvastatin 20mg at bedtime for Hyperlipidemia.",
      "tags": [
        "FACT_MEDICATION",
        "FACT_CONDITION",
        "ORGAN_ENDOCRINE",
        "ORGAN_CARDIAC",
        "MEDCLASS_ANTIDIABETIC_ORAL",
        "MEDCLASS_ANTIHYPERTENSIVE",
        "MEDCLASS_STATIN"
      ]
    }
  ]
}
```

---

## Example 1.2: Antibiotic Prescription (Poor OCR Quality)

**Raw Input (OCR Result with errors):**
```
URGENT CARE CLINIC
Dr. M. Johnson
01/20/2025

Rx: Amoxicillin-Clavulanate 875/125mg
Sig: 1 tab PO BID x 10 days

Dx: Acute sinuitis
```

**Expected Extraction:**
```json
{
  "facts": [
    {
      "id": "acn_med_001",
      "fact_type": "FACT_MEDICATION",
      "raw_name": "Amoxicillin-Clavulanate 875/125mg 1 tab PO BID x 10 days",
      "assertion": "present",
      "status": "active",
      "data": {
        "drug_name_raw": "Amoxicillin-Clavulanate",
        "drug_name_inn": "amoxicillin/clavulanic acid",
        "drug_name_normalized": "amoxicillin-clavulanate",
        "dose_value": 875,
        "dose_unit": "mg",
        "dose_secondary": "125mg clavulanate",
        "route": "PO",
        "frequency": "BID",
        "duration_value": 10,
        "duration_unit": "days",
        "indication": "acute sinusitis"
      },
      "tags": [
        "FACT_MEDICATION",
        "MEDCLASS_ANTIBIOTIC",
        "MEDCLASS_BETA_LACTAM",
        "MEDCLASS_PENICILLIN",
        "ORGAN_INFECTIOUS",
        "ORGAN_ENT",
        "ORGAN_RESPIRATORY",
        "ASSERT_PRESENT",
        "TEMP_CURRENT",
        "TEMP_ACUTE"
      ],
      "confidence": 0.92,
      "links": [
        {
          "target": "acn_cond_001",
          "relationship": "indicated_for",
          "rationale": "indication stated: acute sinusitis"
        }
      ]
    },
    {
      "id": "acn_cond_001",
      "fact_type": "FACT_CONDITION",
      "raw_name": "Acute sinuitis",
      "assertion": "present",
      "status": "active",
      "data": {
        "condition_raw": "Acute sinuitis",
        "condition_normalized": "Acute Sinusitis",
        "ocr_corrected": true,
        "status": "active"
      },
      "tags": [
        "FACT_CONDITION",
        "COND_SINUSITIS",
        "ORGAN_ENT",
        "ORGAN_RESPIRATORY",
        "ORGAN_INFECTIOUS",
        "ASSERT_PRESENT",
        "TEMP_ACUTE"
      ],
      "confidence": 0.88
    }
  ]
}
```

**Note:** Confidence lowered to 0.88 for condition due to OCR error ("sinuitis" → "sinusitis").

---

## Example 1.3: Controlled Substance Prescription

**Raw Input:**
```
DEA# BJ1234567
Dr. Brian Johnson, MD
Pain Management Specialist

Patient: Mary Williams  DOB: 03/22/1970

Rx: Oxycodone HCl 5mg
    Take 1 tablet by mouth every 6 hours as needed for pain
    #60 tablets, No refills

Dx: Chronic low back pain, lumbar radiculopathy
Date: 01/18/2025
```

**Expected Extraction:**
```json
{
  "facts": [
    {
      "id": "acn_med_001",
      "fact_type": "FACT_MEDICATION",
      "raw_name": "Oxycodone HCl 5mg every 6 hours as needed for pain",
      "assertion": "present",
      "status": "active",
      "data": {
        "drug_name_raw": "Oxycodone HCl",
        "drug_name_inn": "oxycodone",
        "drug_name_normalized": "oxycodone",
        "dose_value": 5,
        "dose_unit": "mg",
        "route": "PO",
        "frequency": "Q6H",
        "frequency_modifier": "PRN",
        "frequency_raw": "every 6 hours as needed",
        "prn_reason": "pain",
        "quantity": 60,
        "refills": 0,
        "controlled_substance": true,
        "schedule": "II"
      },
      "tags": [
        "FACT_MEDICATION",
        "MEDCLASS_OPIOID",
        "MEDCLASS_OPIOID_STRONG",
        "MEDCLASS_ANALGESIC",
        "ORGAN_NEURO",
        "ORGAN_MSK",
        "ASSERT_PRESENT",
        "TEMP_CURRENT"
      ],
      "confidence": 0.96,
      "links": [
        {
          "target": "acn_cond_001",
          "relationship": "indicated_for",
          "rationale": "prescribed for chronic low back pain"
        },
        {
          "target": "acn_cond_002",
          "relationship": "indicated_for",
          "rationale": "radicular pain"
        }
      ]
    },
    {
      "id": "acn_cond_001",
      "fact_type": "FACT_CONDITION",
      "raw_name": "Chronic low back pain",
      "assertion": "present",
      "status": "active",
      "data": {
        "condition_raw": "Chronic low back pain",
        "condition_normalized": "Chronic Low Back Pain",
        "status": "active"
      },
      "tags": [
        "FACT_CONDITION",
        "COND_BACK_PAIN",
        "COND_CHRONIC_PAIN",
        "ORGAN_MSK",
        "ORGAN_NEURO",
        "ASSERT_PRESENT",
        "TEMP_CHRONIC",
        "SEV_MODERATE"
      ],
      "confidence": 0.95
    },
    {
      "id": "acn_cond_002",
      "fact_type": "FACT_CONDITION",
      "raw_name": "lumbar radiculopathy",
      "assertion": "present",
      "status": "active",
      "data": {
        "condition_raw": "lumbar radiculopathy",
        "condition_normalized": "Lumbar Radiculopathy",
        "location": "lumbar spine",
        "status": "active"
      },
      "tags": [
        "FACT_CONDITION",
        "COND_NEUROPATHY",
        "COND_RADICULOPATHY",
        "ORGAN_NEURO",
        "ORGAN_MSK",
        "ASSERT_PRESENT",
        "TEMP_CHRONIC"
      ],
      "confidence": 0.95
    }
  ]
}
```
