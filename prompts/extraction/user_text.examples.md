# Examples: patient-typed text

## Example 7.A

**Input:**
```
Hi I've been feeling really tired lately and my feet are swelling up especially at the end of the day. I take metformin for my sugar and lisinopril for blood pressure. I also take something for cholesterol but I can't remember the name it starts with an A I think. My mom had heart problems and passed away from a heart attack at 65. Should I be worried? I've also been getting headaches more often maybe 2-3 times a week.
```

**Output:**
```json
{
  "extraction_id": "user-text-001",
  "source_type": "user_text",
  "extraction_timestamp": "2026-01-03T17:00:00Z",
  "facts": [
    {
      "id": "acn_sym_001",
      "fact_type": "FACT_SYMPTOM",
      "raw_name": "feeling really tired lately",
      "assertion": "present",
      "data": {
        "symptom_raw": "fatigue",
        "onset": "recent/lately",
        "severity_description": "really tired"
      },
      "tags": [
        "FACT_SYMPTOM",
        "SYMPTOM_FATIGUE",
        "ORGAN_GENERAL",
        "ASSERT_PRESENT",
        "TEMP_RECENT"
      ],
      "confidence": 0.9
    },
    {
      "id": "acn_sym_002",
      "fact_type": "FACT_SYMPTOM",
      "raw_name": "feet are swelling up especially at the end of the day",
      "assertion": "present",
      "data": {
        "symptom_raw": "pedal edema",
        "location": "feet",
        "timing": "end of day, worse in evening",
        "pattern": "dependent edema pattern"
      },
      "tags": [
        "FACT_SYMPTOM",
        "SYMPTOM_EDEMA",
        "ORGAN_CARDIAC",
        "ORGAN_VASCULAR",
        "ASSERT_PRESENT",
        "TEMP_RECENT"
      ],
      "confidence": 0.92
    },
    {
      "id": "acn_sym_003",
      "fact_type": "FACT_SYMPTOM",
      "raw_name": "getting headaches more often maybe 2-3 times a week",
      "assertion": "present",
      "data": {
        "symptom_raw": "headaches",
        "frequency": "2-3 times per week",
        "pattern": "increasing frequency"
      },
      "tags": [
        "FACT_SYMPTOM",
        "SYMPTOM_HEADACHE",
        "ORGAN_NEURO",
        "ASSERT_PRESENT",
        "TEMP_RECENT",
        "TEMP_INTERMITTENT"
      ],
      "confidence": 0.88
    },
    {
      "id": "acn_med_001",
      "fact_type": "FACT_MEDICATION",
      "raw_name": "metformin for my sugar",
      "assertion": "present",
      "status": "active",
      "data": {
        "drug_name_raw": "Metformin",
        "drug_name_inn": "metformin",
        "indication": "diabetes (sugar)"
      },
      "tags": [
        "FACT_MEDICATION",
        "MEDCLASS_BIGUANIDE",
        "MEDCLASS_ANTIDIABETIC_ORAL",
        "ORGAN_ENDOCRINE",
        "ASSERT_PRESENT",
        "TEMP_CURRENT"
      ],
      "confidence": 0.95,
      "links": [
        {
          "target": "acn_cond_001",
          "relationship": "indicated_for",
          "rationale": "indication stated: diabetes (sugar)"
        }
      ]
    },
    {
      "id": "acn_med_002",
      "fact_type": "FACT_MEDICATION",
      "raw_name": "lisinopril for blood pressure",
      "assertion": "present",
      "status": "active",
      "data": {
        "drug_name_raw": "Lisinopril",
        "drug_name_inn": "lisinopril",
        "indication": "hypertension (blood pressure)"
      },
      "tags": [
        "FACT_MEDICATION",
        "MEDCLASS_ACE_INHIBITOR",
        "MEDCLASS_ANTIHYPERTENSIVE",
        "ORGAN_CARDIAC",
        "ASSERT_PRESENT",
        "TEMP_CURRENT"
      ],
      "confidence": 0.95,
      "links": [
        {
          "target": "acn_cond_002",
          "relationship": "indicated_for",
          "rationale": "indication stated: hypertension (blood pressure)"
        }
      ]
    },
    {
      "id": "acn_med_003",
      "fact_type": "FACT_MEDICATION",
      "raw_name": "something for cholesterol... starts with an A",
      "assertion": "present",
      "status": "active",
      "data": {
        "drug_name_raw": "Unknown - likely Atorvastatin",
        "drug_class": "statin",
        "indication": "cholesterol",
        "name_hint": "starts with A"
      },
      "tags": [
        "FACT_MEDICATION",
        "MEDCLASS_STATIN",
        "ORGAN_CARDIAC",
        "ASSERT_PRESENT",
        "TEMP_CURRENT"
      ],
      "confidence": 0.7,
      "links": [
        {
          "target": "acn_cond_003",
          "relationship": "indicated_for",
          "rationale": "indication stated: cholesterol"
        }
      ]
    },
    {
      "id": "acn_cond_001",
      "fact_type": "FACT_CONDITION",
      "raw_name": "I take metformin for my sugar",
      "assertion": "present",
      "status": "active",
      "data": {
        "condition_raw": "diabetes",
        "evidence": "taking metformin",
        "status": "active"
      },
      "tags": [
        "FACT_CONDITION",
        "COND_DIABETES",
        "ORGAN_ENDOCRINE",
        "ASSERT_PRESENT",
        "TEMP_CHRONIC"
      ],
      "confidence": 0.9
    },
    {
      "id": "acn_cond_002",
      "fact_type": "FACT_CONDITION",
      "raw_name": "lisinopril for blood pressure",
      "assertion": "present",
      "status": "active",
      "data": {
        "condition_raw": "hypertension",
        "evidence": "taking lisinopril",
        "status": "active"
      },
      "tags": [
        "FACT_CONDITION",
        "COND_HYPERTENSION",
        "ORGAN_CARDIAC",
        "ASSERT_PRESENT",
        "TEMP_CHRONIC"
      ],
      "confidence": 0.9
    },
    {
      "id": "acn_cond_003",
      "fact_type": "FACT_CONDITION",
      "raw_name": "something for cholesterol",
      "assertion": "present",
      "status": "active",
      "data": {
        "condition_raw": "hyperlipidemia/dyslipidemia",
        "evidence": "taking cholesterol medication",
        "status": "active"
      },
      "tags": [
        "FACT_CONDITION",
        "COND_DYSLIPIDEMIA",
        "ORGAN_CARDIAC",
        "ASSERT_PRESENT",
        "TEMP_CHRONIC"
      ],
      "confidence": 0.85
    },
    {
      "id": "acn_cond_004",
      "fact_type": "FACT_CONDITION",
      "raw_name": "mom had heart problems and passed away from a heart attack at 65",
      "assertion": "present",
      "subject": "family",
      "status": "unknown",
      "data": {
        "condition_raw": "heart attack / CAD",
        "family_member": "mother",
        "age_at_event": 65,
        "outcome": "fatal"
      },
      "tags": [
        "FACT_CONDITION",
        "COND_CAD",
        "COND_MI",
        "ORGAN_CARDIAC",
        "ASSERT_FAMILY_HISTORY"
      ],
      "confidence": 0.95
    }
  ],
  "text_chunks": [
    {
      "raw_text": "Patient reporting fatigue, lower extremity edema (worse at end of day), and increased headache frequency (2-3x/week). Taking metformin, lisinopril, and a statin (possibly atorvastatin) for diabetes, hypertension, and dyslipidemia respectively. Notable family history of fatal MI in mother at age 65. Patient expressing concern about cardiac symptoms.",
      "tags": [
        "SYMPTOM_FATIGUE",
        "SYMPTOM_EDEMA",
        "SYMPTOM_HEADACHE",
        "COND_DIABETES",
        "COND_HYPERTENSION",
        "ORGAN_CARDIAC"
      ],
      "chunk_type": "narrative"
    },
    {
      "raw_text": "Hi I've been feeling really tired lately and my feet are swelling up especially at the end of the day. I take metformin for my sugar and lisinopril for blood pressure. I also take something for cholesterol but I can't remember the name it starts with an A I think. My mom had heart problems and passed away from a heart attack at 65. Should I be worried? I've also been getting headaches more often maybe 2-3 times a week.",
      "tags": [
        "FACT_SYMPTOM",
        "FACT_MEDICATION",
        "ORGAN_CARDIAC"
      ],
      "chunk_type": "narrative"
    }
  ],
  "extraction_notes": "Patient-entered text describing symptoms concerning for possible cardiac involvement (fatigue, pedal edema) in context of diabetes, hypertension, dyslipidemia, and family history of premature cardiac death. Patient expressing concern. Statin name uncertain but likely atorvastatin based on 'starts with A' hint. Recommend clarification of specific statin and clinical evaluation given symptom pattern."
}
```

## Example 5.1: Patient Free-Text Entry

**Raw Input:**
```
I'm a 45 year old woman. I have high blood pressure and take a water pill 
for it - I think it's called hydrochlorothiazide 25mg once a day. I also 
have anxiety and take Lexapro. My mom had breast cancer and my dad has 
heart problems - he had a heart attack at 60. I don't smoke but I drink 
wine occasionally. I've been having headaches lately, mostly in the 
afternoon, and sometimes I feel dizzy when I stand up too fast. No 
allergies to any medicines. I had my gallbladder removed about 5 years ago.
```

**Expected Extraction:**
```json
{
  "facts": [
    {
      "id": "acn_obs_001",
      "fact_type": "FACT_OBSERVATION",
      "raw_name": "45 year old woman",
      "assertion": "present",
      "data": {
        "age": 45,
        "sex": "female"
      },
      "tags": [
        "FACT_OBSERVATION",
        "DEMO_AGE",
        "DEMO_SEX"
      ],
      "confidence": 0.98
    },
    {
      "id": "acn_cond_001",
      "fact_type": "FACT_CONDITION",
      "raw_name": "high blood pressure",
      "assertion": "present",
      "status": "active",
      "data": {
        "condition_raw": "high blood pressure",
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
      "confidence": 0.95
    },
    {
      "id": "acn_cond_002",
      "fact_type": "FACT_CONDITION",
      "raw_name": "anxiety",
      "assertion": "present",
      "status": "active",
      "data": {
        "condition_raw": "anxiety",
        "condition_normalized": "Anxiety Disorder",
        "status": "active"
      },
      "tags": [
        "FACT_CONDITION",
        "COND_ANXIETY",
        "ORGAN_PSYCH",
        "ASSERT_PRESENT",
        "TEMP_CHRONIC"
      ],
      "confidence": 0.93
    },
    {
      "id": "acn_med_001",
      "fact_type": "FACT_MEDICATION",
      "raw_name": "water pill - hydrochlorothiazide 25mg once a day",
      "assertion": "present",
      "status": "active",
      "data": {
        "drug_name_raw": "hydrochlorothiazide",
        "drug_name_inn": "hydrochlorothiazide",
        "lay_term": "water pill",
        "dose_value": 25,
        "dose_unit": "mg",
        "frequency": "QD"
      },
      "tags": [
        "FACT_MEDICATION",
        "MEDCLASS_DIURETIC",
        "MEDCLASS_DIURETIC_THIAZIDE",
        "ORGAN_CARDIAC",
        "ORGAN_RENAL",
        "ASSERT_PRESENT",
        "TEMP_CURRENT"
      ],
      "confidence": 0.92
    },
    {
      "id": "acn_med_002",
      "fact_type": "FACT_MEDICATION",
      "raw_name": "Lexapro",
      "assertion": "present",
      "status": "active",
      "data": {
        "drug_name_raw": "Lexapro",
        "drug_name_inn": "escitalopram",
        "drug_name_generic": "escitalopram",
        "indication": "anxiety"
      },
      "tags": [
        "FACT_MEDICATION",
        "MEDCLASS_ANTIDEPRESSANT",
        "MEDCLASS_SSRI",
        "ORGAN_PSYCH",
        "ASSERT_PRESENT",
        "TEMP_CURRENT"
      ],
      "confidence": 0.95,
      "links": [
        {
          "target": "acn_cond_002",
          "relationship": "indicated_for",
          "rationale": "indication stated: anxiety"
        }
      ]
    },
    {
      "id": "acn_fam_001",
      "fact_type": "FACT_FAMILY_HISTORY",
      "raw_name": "mom had breast cancer",
      "assertion": "present",
      "subject": "family",
      "data": {
        "relative": "mother",
        "condition": "breast cancer"
      },
      "tags": [
        "FACT_FAMILY_HISTORY",
        "COND_CANCER",
        "COND_CANCER_BREAST",
        "ORGAN_REPRODUCTIVE",
        "ORGAN_ONCOLOGIC",
        "ASSERT_FAMILY_HISTORY"
      ],
      "confidence": 0.95
    },
    {
      "id": "acn_fam_002",
      "fact_type": "FACT_FAMILY_HISTORY",
      "raw_name": "dad had heart attack at 60",
      "assertion": "present",
      "subject": "family",
      "data": {
        "relative": "father",
        "condition": "myocardial infarction",
        "age_at_onset": 60
      },
      "tags": [
        "FACT_FAMILY_HISTORY",
        "COND_MI",
        "ORGAN_CARDIAC",
        "ASSERT_FAMILY_HISTORY"
      ],
      "confidence": 0.95
    },
    {
      "id": "acn_soc_001",
      "fact_type": "FACT_SOCIAL_HISTORY",
      "raw_name": "don't smoke",
      "assertion": "absent",
      "data": {
        "factor": "smoking",
        "status": "never"
      },
      "tags": [
        "FACT_SOCIAL_HISTORY",
        "SOCIAL_TOBACCO",
        "ASSERT_NEGATED"
      ],
      "confidence": 0.95
    },
    {
      "id": "acn_soc_002",
      "fact_type": "FACT_SOCIAL_HISTORY",
      "raw_name": "drink wine occasionally",
      "assertion": "present",
      "data": {
        "factor": "alcohol",
        "status": "occasional",
        "type": "wine"
      },
      "tags": [
        "FACT_SOCIAL_HISTORY",
        "SOCIAL_ALCOHOL",
        "ASSERT_PRESENT"
      ],
      "confidence": 0.93
    },
    {
      "id": "acn_sym_001",
      "fact_type": "FACT_SYMPTOM",
      "raw_name": "headaches lately, mostly in the afternoon",
      "assertion": "present",
      "data": {
        "symptom_raw": "headaches",
        "present": true,
        "timing": "afternoon",
        "onset": "recent"
      },
      "tags": [
        "FACT_SYMPTOM",
        "SYMPTOM_HEADACHE",
        "ORGAN_NEURO",
        "ASSERT_PRESENT",
        "TEMP_CURRENT",
        "TEMP_RECENT"
      ],
      "confidence": 0.92
    },
    {
      "id": "acn_sym_002",
      "fact_type": "FACT_SYMPTOM",
      "raw_name": "feel dizzy when I stand up too fast",
      "assertion": "present",
      "data": {
        "symptom_raw": "dizziness",
        "present": true,
        "type": "orthostatic",
        "trigger": "standing up"
      },
      "tags": [
        "FACT_SYMPTOM",
        "SYMPTOM_DIZZINESS",
        "ORGAN_NEURO",
        "ORGAN_CARDIAC",
        "ASSERT_PRESENT",
        "TEMP_CURRENT",
        "TEMP_INTERMITTENT"
      ],
      "confidence": 0.9
    },
    {
      "id": "acn_allergy_001",
      "fact_type": "FACT_ALLERGY",
      "raw_name": "No allergies to any medicines",
      "assertion": "absent",
      "status": "unknown",
      "data": {
        "allergen": "medications",
        "status": "none reported"
      },
      "tags": [
        "FACT_ALLERGY",
        "ASSERT_NEGATED"
      ],
      "confidence": 0.95
    },
    {
      "id": "acn_proc_001",
      "fact_type": "FACT_PROCEDURE",
      "raw_name": "gallbladder removed about 5 years ago",
      "assertion": "present",
      "data": {
        "procedure_raw": "cholecystectomy",
        "lay_term": "gallbladder removed",
        "approximate_date": "5 years ago"
      },
      "tags": [
        "FACT_PROCEDURE",
        "PROC_SURGERY_MINOR",
        "ORGAN_GI",
        "ORGAN_HEPATIC",
        "ASSERT_HISTORY_OF",
        "TEMP_PAST"
      ],
      "confidence": 0.93
    }
  ]
}
```
